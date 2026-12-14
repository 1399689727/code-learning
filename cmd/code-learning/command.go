// 文件功能：定义 Code Learning 命令选项并解析命令行参数。
package main

import (
	"errors"
	"fmt"
	"strings"
)

// Command 标识命令行请求的应用操作。
type Command string

const (
	CommandTopics   Command = "topics"
	CommandHelp     Command = "help"
	CommandShow     Command = "show"
	CommandGuide    Command = "guide"
	CommandExample  Command = "example"
	CommandSearch   Command = "search"
	CommandDone     Command = "done"
	CommandUndo     Command = "undo"
	CommandAddTopic Command = "topic-add"
	CommandLearn    Command = "learn"
	CommandClean    Command = "clean"
	CommandProjects Command = "projects"
)

// CommandOptions 保存校验后的命令及其参数。
type CommandOptions struct {
	Command Command
	Args    []string
	All     bool
	JSON    bool
	Debug   bool
	Project string
}

// UnknownCommandError 表示用户输入了未注册的命令。
type UnknownCommandError struct {
	Name string
}

// Error 返回未知命令的用户可读错误。
func (err UnknownCommandError) Error() string {
	return fmt.Sprintf("未知命令 %q", err.Name)
}

// ParseArgs 解析并校验 Code Learning 命令行参数；args 不包含可执行文件名。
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

// parseCommandArgs 解析去除全局 --debug 选项后的具体命令及参数。
func parseCommandArgs(args []string) (CommandOptions, error) {
	if len(args) == 0 {
		return CommandOptions{Command: CommandTopics}, nil
	}

	name, rest := args[0], args[1:]
	switch name {
	case "help", "-h", "--help":
		return CommandOptions{Command: CommandHelp}, nil
	case "show":
		if len(rest) != 1 {
			return CommandOptions{}, errors.New("用法: code-learning show <主题ID>")
		}
		return CommandOptions{Command: CommandShow, Args: rest}, nil
	case "guide":
		if len(rest) != 1 {
			return CommandOptions{}, errors.New("用法: code-learning guide <项目名或项目ID>")
		}
		return CommandOptions{Command: CommandGuide, Args: rest}, nil
	case "example":
		if len(rest) != 1 {
			return CommandOptions{}, errors.New("用法: code-learning example <主题ID>")
		}
		return CommandOptions{Command: CommandExample, Args: rest}, nil
	case "search":
		if len(rest) != 1 {
			return CommandOptions{}, errors.New("用法: code-learning search <关键词>")
		}
		if strings.TrimSpace(rest[0]) == "" {
			return CommandOptions{}, errors.New("搜索关键词不能为空")
		}
		return CommandOptions{Command: CommandSearch, Args: rest}, nil
	case "done", "undo":
		if len(rest) != 1 {
			return CommandOptions{}, fmt.Errorf("用法: code-learning %s <主题ID>", name)
		}
		command := CommandDone
		if name == "undo" {
			command = CommandUndo
		}
		return CommandOptions{Command: command, Args: rest}, nil
	case "topic":
		if len(rest) != 2 || rest[0] != "add" || rest[1] != "--json" {
			return CommandOptions{}, errors.New("用法: code-learning topic add --json < topic-record.json")
		}
		return CommandOptions{Command: CommandAddTopic}, nil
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
	case "projects":
		if len(rest) == 0 {
			return CommandOptions{Command: CommandProjects}, nil
		}
		if len(rest) == 1 && rest[0] == "--json" {
			return CommandOptions{Command: CommandProjects, JSON: true}, nil
		}
		return CommandOptions{}, errors.New("用法: code-learning projects [--json]")
	case "topics":
		if len(rest) == 0 || strings.TrimSpace(rest[0]) == "" {
			return CommandOptions{}, errors.New("用法: code-learning topics <项目名或项目ID> [--all] [--json]")
		}
		options := CommandOptions{Command: CommandTopics, Project: strings.TrimSpace(rest[0])}
		for _, option := range rest[1:] {
			switch option {
			case "--all":
				options.All = true
			case "--json":
				options.JSON = true
			default:
				return CommandOptions{}, fmt.Errorf("未知 topics 选项 %q；用法: code-learning topics <项目名或项目ID> [--all] [--json]", option)
			}
		}
		return options, nil
	default:
		return CommandOptions{}, UnknownCommandError{Name: name}
	}
}
