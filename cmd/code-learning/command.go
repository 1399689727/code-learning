// 文件功能：解析命令名称和选项，将校验后的参数交给命令处理函数。
package main

import (
	"errors"
	"fmt"
	"strings"
)

// Command 表示用户要执行的命令。
type Command string

const (
	CommandTopics            Command = "topics"
	CommandSetDefaultProject Command = "set-default-project"
	CommandSetDefaultTopic   Command = "set-default-topic"
	CommandHelp              Command = "help"
	CommandShow              Command = "show"
	CommandExample           Command = "example"
	CommandFix               Command = "fix"
	CommandSearch            Command = "search"
	CommandDone              Command = "done"
	CommandUndo              Command = "undo"
	CommandLearn             Command = "learn"
	CommandClean             Command = "clean"
	CommandProjects          Command = "projects"
	CommandAnalyze           Command = "analyze"
	CommandAnalyzeSDD        Command = "analyze-sdd"
	CommandAnalyzeComment    Command = "analyze-comment"
)

// CommandOptions 保存检查通过的命令、参数和选项。
type CommandOptions struct {
	Command     Command
	Args        []string
	All         bool
	Debug       bool
	AnalyzeMode string
}

// UnknownCommandError 表示用户输入的命令不存在。
type UnknownCommandError struct {
	Name string
}

// Error 返回提示用户命令无效的信息。
func (err UnknownCommandError) Error() string {
	return fmt.Sprintf("未知命令 %q", err.Name)
}

// ParseArgs 检查 Code Learning 命令行参数。args 不包含程序名。
func ParseArgs(args []string) (CommandOptions, error) {
	filtered := make([]string, 0, len(args))
	debug := false
	for _, arg := range args {
		if arg == "--debug" {
			debug = true
			continue
		}
		filtered = append(filtered, arg)
	}
	options, err := parseCommandArgs(filtered)
	options.Debug = debug
	return options, err
}

// parseCommandArgs 解析已移除全局 --debug 选项的命令和参数。
func parseCommandArgs(args []string) (CommandOptions, error) {
	if len(args) == 0 {
		return CommandOptions{Command: CommandTopics}, nil
	}
	if args[0] == "--all" && len(args) == 1 {
		return CommandOptions{Command: CommandTopics, All: true}, nil
	}

	name, rest := args[0], args[1:]
	switch name {
	case "help", "-h", "--help":
		return CommandOptions{Command: CommandHelp}, nil
	case "show":
		if len(rest) > 1 {
			return CommandOptions{}, errors.New("用法: code-learning show [主题ID]")
		}
		return CommandOptions{Command: CommandShow, Args: rest}, nil
	case "example":
		if len(rest) > 1 {
			return CommandOptions{}, errors.New("用法: code-learning example [主题ID]")
		}
		return CommandOptions{Command: CommandExample, Args: rest}, nil
	case "fix":
		if len(rest) > 1 || (len(rest) == 1 && strings.TrimSpace(rest[0]) == "") {
			return CommandOptions{}, errors.New("用法: code-learning fix [主题ID]")
		}
		return CommandOptions{Command: CommandFix, Args: rest}, nil
	case "search":
		if len(rest) != 1 {
			return CommandOptions{}, errors.New("用法: code-learning search <关键词>")
		}
		if strings.TrimSpace(rest[0]) == "" {
			return CommandOptions{}, errors.New("搜索关键词不能为空")
		}
		return CommandOptions{Command: CommandSearch, Args: rest}, nil
	case "done", "undo":
		if len(rest) > 1 {
			return CommandOptions{}, fmt.Errorf("用法: code-learning %s [主题ID]", name)
		}
		command := CommandDone
		if name == "undo" {
			command = CommandUndo
		}
		return CommandOptions{Command: command, Args: rest}, nil
	case "learn":
		if len(rest) != 1 {
			return CommandOptions{}, errors.New("用法: code-learning learn <项目绝对路径>")
		}
		return CommandOptions{Command: CommandLearn, Args: rest}, nil
	case "clean":
		if len(rest) != 1 {
			return CommandOptions{}, errors.New("用法: code-learning clean <项目绝对路径>")
		}
		return CommandOptions{Command: CommandClean, Args: rest}, nil
	case "analyze":
		if len(rest) != 1 || strings.TrimSpace(rest[0]) == "" {
			return CommandOptions{}, errors.New("用法: code-learning analyze <项目绝对路径>")
		}
		return CommandOptions{Command: CommandAnalyze, Args: rest, AnalyzeMode: "full"}, nil
	case "analyze-sdd", "analyze-comment":
		if len(rest) != 1 || strings.TrimSpace(rest[0]) == "" {
			return CommandOptions{}, fmt.Errorf("用法: code-learning %s <项目绝对路径>", name)
		}
		mode := "sdd"
		command := CommandAnalyzeSDD
		if name == "analyze-comment" {
			mode = "comment"
			command = CommandAnalyzeComment
		}
		return CommandOptions{Command: command, Args: rest, AnalyzeMode: mode}, nil
	case "projects":
		if len(rest) == 0 {
			return CommandOptions{Command: CommandProjects}, nil
		}
		return CommandOptions{}, errors.New("用法: code-learning projects")
	case "set-default-project":
		if len(rest) != 1 || strings.TrimSpace(rest[0]) == "" || strings.HasPrefix(rest[0], "--") {
			return CommandOptions{}, errors.New("用法: code-learning set-default-project <项目名或项目ID|all>")
		}
		return CommandOptions{Command: CommandSetDefaultProject, Args: []string{strings.TrimSpace(rest[0])}}, nil
	case "set-default-topic":
		if len(rest) != 1 || strings.TrimSpace(rest[0]) == "" {
			return CommandOptions{}, errors.New("用法: code-learning set-default-topic <主题ID>")
		}
		return CommandOptions{Command: CommandSetDefaultTopic, Args: []string{strings.TrimSpace(rest[0])}}, nil
	default:
		return CommandOptions{}, UnknownCommandError{Name: name}
	}
}
