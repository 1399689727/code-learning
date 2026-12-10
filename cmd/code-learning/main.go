// Package main 提供 Code Learning 命令行程序入口。
package main

import (
	"fmt"
	"os"

	"code-learning/internal/command"
)

// main 将命令参数交给命令层，并在命令失败时返回非零进程状态。
func main() {
	if err := command.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "code-learning:", err)
		os.Exit(1)
	}
}
