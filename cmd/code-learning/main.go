// 文件功能：解析命令行请求、组装应用依赖并执行 Code Learning 命令。
package main

import (
	"fmt"
	"os"
)

// main 运行命令入口，并在命令失败时返回非零进程状态。
func main() {
	args := os.Args[1:]
	options, _ := ParseArgs(args)
	logger := newCommandLogger(options.Debug, os.Stderr)
	if err := run(args, os.Stdin, os.Stdout, os.Stderr, buildDependencies(logger)); err != nil {
		fmt.Fprintln(os.Stderr, "code-learning:", err)
		os.Exit(1)
	}
}
