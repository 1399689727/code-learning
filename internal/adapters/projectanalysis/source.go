// 文件功能：扫描项目自有 Go/Python 源码、校验模型注释结果并安全写回文件。
package projectanalysis

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"code-learning/internal/app/ports"
	"code-learning/internal/model"
)

// SourceFile 保存一个已筛选源码文件的项目相对路径、正文和权限。
type SourceFile = model.AnalysisSourceFile

// Tools 实现 Analyze 用例需要的源码操作端口。
type Tools struct{}

func (Tools) Scan(root, language string) ([]model.AnalysisSourceFile, int, error) {
	return Scan(root, language)
}
func (Tools) Hash(content string) string { return Hash(content) }
func (Tools) ValidateSymbol(ctx context.Context, language, source, symbol string) error {
	return ValidateSymbol(ctx, language, source, symbol)
}
func (Tools) SameExecutableTokens(ctx context.Context, language, before, after string) error {
	return SameExecutableTokens(ctx, language, before, after)
}
func (Tools) FindSymbolEvidence(ctx context.Context, language string, files []model.AnalysisSourceFile, symbols []string) ([]model.AnalysisSymbolEvidence, []string, error) {
	return FindSymbolEvidence(ctx, language, files, symbols)
}
func (Tools) WriteAtomic(root, relative string, content []byte, mode fs.FileMode) error {
	return WriteAtomic(root, relative, content, mode)
}
func (Tools) WriteAtomicIfHash(root, relative string, content []byte, mode fs.FileMode, expectedHash string) error {
	return WriteAtomicIfHash(root, relative, content, mode, expectedHash)
}
func (Tools) SDDDirectoryMatches(root string, artifacts []model.AnalysisArtifact) (bool, error) {
	return SDDDirectoryMatches(root, artifacts)
}
func (Tools) RebuildSDDDirectory(root string, artifacts []model.AnalysisArtifact) (string, error) {
	return RebuildSDDDirectory(root, artifacts)
}
func (Tools) BackupSDDDirectory(root string) (string, error) {
	return BackupSDDDirectory(root)
}

var excludedDirectories = map[string]struct{}{
	".git": {}, ".codegraphy": {}, "vendor": {}, "node_modules": {}, "build": {}, "dist": {}, "target": {}, "bin": {},
	".venv": {}, "venv": {}, "env": {}, "__pycache__": {}, "site-packages": {}, ".mypy_cache": {},
	".pytest_cache": {}, ".tox": {}, "coverage": {},
}

// Scan 读取根目录下未被规则排除的 Go 或 Python 源文件，并返回跳过文件数。
// 目录符号链接不会遍历，文件符号链接不会读取；自动生成标记由文件头识别。
func Scan(root, language string) ([]SourceFile, int, error) {
	extension := ".go"
	if language == "Python" {
		extension = ".py"
	} else if language != "Go" {
		return nil, 0, fmt.Errorf("不支持的项目语言 %q", language)
	}
	var files []SourceFile
	skipped := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("扫描项目路径 %q 失败: %w", path, walkErr)
		}
		if path == root {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			skipped++
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			_, excluded := excludedDirectories[entry.Name()]
			projectLearningMaterials := entry.Name() == "code-learning" && filepath.Clean(path) == filepath.Join(filepath.Clean(root), "code-learning")
			if excluded || projectLearningMaterials {
				skipped++
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || filepath.Ext(entry.Name()) != extension {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("读取源码 %q 失败: %w", path, err)
		}
		if generatedSource(path, data, language) {
			skipped++
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("计算源码相对路径失败: %w", err)
		}
		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("读取源码权限 %q 失败: %w", relative, err)
		}
		files = append(files, SourceFile{Path: filepath.ToSlash(relative), Content: string(data), Mode: info.Mode().Perm()})
		return nil
	})
	if err != nil {
		return nil, skipped, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	if len(files) == 0 {
		return nil, skipped, errors.New("项目中没有可分析的 Go/Python 源码文件")
	}
	return files, skipped, nil
}

// generatedSource 识别常见代码生成标记及生成文件命名。
func generatedSource(path string, content []byte, language string) bool {
	base := strings.ToLower(filepath.Base(path))
	if strings.HasSuffix(base, "_generated.go") || strings.HasSuffix(base, ".pb.go") || strings.HasSuffix(base, "_pb2.py") || strings.HasSuffix(base, "_pb2_grpc.py") {
		return true
	}
	header := string(content)
	if len(header) > 4096 {
		header = header[:4096]
	}
	lower := strings.ToLower(header)
	if language == "Go" && strings.Contains(header, "Code generated") && strings.Contains(header, "DO NOT EDIT.") {
		return true
	}
	return strings.Contains(lower, "@generated") || strings.Contains(lower, "auto-generated file") || strings.Contains(lower, "automatically generated") || strings.Contains(lower, "do not edit")
}

// Hash 返回内容的 SHA-256 十六进制摘要。
func Hash(content string) string {
	digest := sha256.Sum256([]byte(content))
	return hex.EncodeToString(digest[:])
}

// SameExecutableTokens 确认生成正文可解析，且去除注释后 token 与输入逐项相同。
// Go 使用 go/scanner；Python 调用标准库 tokenize 并将 STRING token（包括 docstring）纳入比较。
func SameExecutableTokens(ctx context.Context, language, before, after string) error {
	switch language {
	case "Go":
		beforeTokens, err := goTokens(before)
		if err != nil {
			return fmt.Errorf("原 Go 源码解析失败: %w", err)
		}
		afterTokens, err := goTokens(after)
		if err != nil {
			return fmt.Errorf("生成的 Go 源码解析失败: %w", err)
		}
		if mismatch, found := firstGoTokenMismatch(beforeTokens, afterTokens); found {
			return mismatch
		}
		return nil
	case "Python":
		beforeTokens, err := pythonTokens(ctx, before)
		if err != nil {
			return fmt.Errorf("原 Python 源码 tokenize 失败: %w", err)
		}
		afterTokens, err := pythonTokens(ctx, after)
		if err != nil {
			return fmt.Errorf("生成的 Python 源码 tokenize 失败: %w", err)
		}
		if !equalTokens(beforeTokens, afterTokens) {
			return errors.New("生成的 Python 源码改变了非注释 token 或 docstring")
		}
		return nil
	default:
		return fmt.Errorf("不支持验证语言 %q", language)
	}
}

type goToken struct {
	kind    string
	literal string
	line    int
	column  int
}

func goTokens(content string) ([]goToken, error) {
	fileSet := token.NewFileSet()
	if _, err := parser.ParseFile(fileSet, "source.go", content, parser.AllErrors); err != nil {
		return nil, err
	}
	file := fileSet.AddFile("source.go", fileSet.Base(), len(content))
	var scannerValue scanner.Scanner
	scannerValue.Init(file, []byte(content), nil, scanner.ScanComments)
	var values []goToken
	for {
		position, tok, literal := scannerValue.Scan()
		if tok == token.EOF {
			location := file.Position(position)
			values = append(values, goToken{kind: "EOF", line: location.Line, column: location.Column})
			return values, nil
		}
		if tok == token.COMMENT {
			continue
		}
		if literal == "" {
			literal = tok.String()
		}
		location := file.Position(position)
		values = append(values, goToken{kind: tok.String(), literal: literal, line: location.Line, column: location.Column})
	}
}

func firstGoTokenMismatch(before, after []goToken) (*ports.SourceTokenMismatchError, bool) {
	limit := len(before)
	if len(after) > limit {
		limit = len(after)
	}
	first := -1
	differences := 0
	for index := 0; index < limit; index++ {
		if index >= len(before) || index >= len(after) || before[index].kind != after[index].kind || before[index].literal != after[index].literal {
			differences++
			if first < 0 {
				first = index
			}
		}
	}
	if first < 0 {
		return nil, false
	}
	beforeToken := goToken{kind: "EOF"}
	afterToken := goToken{kind: "EOF"}
	if first < len(before) {
		beforeToken = before[first]
	}
	if first < len(after) {
		afterToken = after[first]
	}
	return &ports.SourceTokenMismatchError{
		Index:           first + 1,
		BeforeKind:      beforeToken.kind,
		AfterKind:       afterToken.kind,
		BeforeLine:      beforeToken.line,
		BeforeColumn:    beforeToken.column,
		AfterLine:       afterToken.line,
		AfterColumn:     afterToken.column,
		DifferenceCount: differences,
	}, true
}

func pythonTokens(ctx context.Context, content string) ([]string, error) {
	const tokenizeScript = `import io,json,sys,tokenize
source=sys.stdin.read()
try:
    tokens=[(item.type,item.string) for item in tokenize.generate_tokens(io.StringIO(source).readline) if item.type not in (tokenize.COMMENT,tokenize.NL,tokenize.ENDMARKER)]
    compile(source,"<analyze>","exec")
    print(json.dumps(tokens,ensure_ascii=False))
except Exception as exc:
    print(str(exc),file=sys.stderr)
    sys.exit(2)
`
	commandContext, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	command := exec.CommandContext(commandContext, "python3", "-c", tokenizeScript)
	command.Stdin = strings.NewReader(content)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("验证 Python 注释需要可用的 python3 解释器")
		}
		return nil, fmt.Errorf("python3 tokenize/compile 执行失败: %s: %w", strings.TrimSpace(stderr.String()), err)
	}
	var tokens [][2]any
	if err := json.Unmarshal(stdout.Bytes(), &tokens); err != nil {
		return nil, fmt.Errorf("解析 python3 tokenize 输出失败: %w", err)
	}
	values := make([]string, 0, len(tokens))
	for _, item := range tokens {
		values = append(values, fmt.Sprintf("%v\x00%v", item[0], item[1]))
	}
	return values, nil
}

func equalTokens(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

// WriteAtomic 将一个项目相对路径文件写入临时文件并原子替换。
// 拒绝目录逃逸、目标符号链接和指向项目外部的父目录符号链接。
func WriteAtomic(root, relative string, content []byte, mode fs.FileMode) error {
	return writeAtomic(root, relative, content, mode, "", nil)
}

// WriteAtomicIfHash 仅在目标文件内容仍与读取时的 SHA-256 一致时原子替换。
func WriteAtomicIfHash(root, relative string, content []byte, mode fs.FileMode, expectedHash string) error {
	if expectedHash == "" {
		return fmt.Errorf("原子写入缺少目标源码摘要")
	}
	return writeAtomic(root, relative, content, mode, expectedHash, nil)
}

func writeAtomic(root, relative string, content []byte, mode fs.FileMode, expectedHash string, beforeFinalHashCheck func(string) error) error {
	clean := filepath.Clean(filepath.FromSlash(relative))
	if filepath.IsAbs(clean) || clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return fmt.Errorf("拒绝写入项目目录外路径 %q", relative)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("解析项目根目录失败: %w", err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return fmt.Errorf("解析项目根目录符号链接失败: %w", err)
	}
	target := filepath.Join(absRoot, clean)
	parent := filepath.Dir(target)
	for ancestor := parent; ; ancestor = filepath.Dir(ancestor) {
		if _, err := os.Lstat(ancestor); err == nil {
			resolvedAncestor, resolveErr := filepath.EvalSymlinks(ancestor)
			if resolveErr != nil || !pathWithin(resolvedRoot, resolvedAncestor) {
				return fmt.Errorf("输出目录超出项目根目录: %q", relative)
			}
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("检查输出目录 %q 失败: %w", relative, err)
		}
		if filepath.Dir(ancestor) == ancestor {
			return fmt.Errorf("无法找到输出目录的现存父目录: %q", relative)
		}
	}
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("创建输出目录 %q 失败: %w", filepath.Dir(relative), err)
	}
	resolvedParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return fmt.Errorf("解析输出目录符号链接失败: %w", err)
	}
	relativeParent, err := filepath.Rel(resolvedRoot, resolvedParent)
	if err != nil || relativeParent == ".." || strings.HasPrefix(relativeParent, ".."+string(filepath.Separator)) {
		return fmt.Errorf("输出目录超出项目根目录: %q", relative)
	}
	if info, err := os.Lstat(target); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return fmt.Errorf("输出目标不是普通文件: %q", relative)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("检查输出目标 %q 失败: %w", relative, err)
	}
	if expectedHash != "" {
		if err := verifyTargetHash(target, relative, expectedHash); err != nil {
			return err
		}
	}
	if mode == 0 {
		mode = 0o644
	}
	temporary, err := os.CreateTemp(parent, ".analyze-*")
	if err != nil {
		return fmt.Errorf("创建输出临时文件失败: %w", err)
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	if err := temporary.Chmod(mode.Perm()); err != nil {
		temporary.Close()
		return fmt.Errorf("设置输出文件权限失败: %w", err)
	}
	if _, err := temporary.Write(content); err != nil {
		temporary.Close()
		return fmt.Errorf("写入输出临时文件失败: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return fmt.Errorf("同步输出临时文件失败: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("关闭输出临时文件失败: %w", err)
	}
	if beforeFinalHashCheck != nil {
		if err := beforeFinalHashCheck(target); err != nil {
			return err
		}
	}
	if expectedHash != "" {
		if err := verifyTargetHash(target, relative, expectedHash); err != nil {
			return err
		}
	}
	if err := os.Rename(temporaryName, target); err != nil {
		return fmt.Errorf("原子替换输出文件失败: %w", err)
	}
	return nil
}

func verifyTargetHash(target, relative, expectedHash string) error {
	info, err := os.Lstat(target)
	if err != nil {
		return fmt.Errorf("写回源码前目标文件已变化 %q: %w", relative, err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("写回源码前目标文件类型已变化 %q", relative)
	}
	current, err := os.ReadFile(target)
	if err != nil {
		return fmt.Errorf("写回源码前重新读取目标文件 %q 失败: %w", relative, err)
	}
	if Hash(string(current)) != expectedHash {
		return fmt.Errorf("写回源码前目标文件内容已变化 %q，拒绝覆盖", relative)
	}
	return nil
}

func pathWithin(root, candidate string) bool {
	relative, err := filepath.Rel(root, candidate)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}
