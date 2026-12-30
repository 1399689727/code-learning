// Package main 提供 Code Learning 命令行入口，组装依赖并返回进程退出状态。
package main

import (
	"fmt"
	"os"
)

// main 执行用户命令；命令失败时以非零状态退出。
func main() {
	args := os.Args[1:]
	options, parseErr := ParseArgs(args)
	logger := newCommandLogger(options.Debug, os.Stderr)
	dependencies := dependencies{logger: logger}
	if parseErr == nil && options.Command != CommandHelp {
		var err error
		dependencies, err = buildDependencies(logger)
		if err != nil {
			fmt.Fprintln(os.Stderr, "code-learning:", err)
			os.Exit(1)
		}
	}
	if err := runParsed(options, parseErr, os.Stdin, os.Stdout, os.Stderr, dependencies); err != nil {
		fmt.Fprintln(os.Stderr, "code-learning:", err)
		os.Exit(1)
	}
}
