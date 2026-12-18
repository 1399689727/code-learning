# Go 包与文件职责

本文按包级和文件级说明当前源码的用途。包注释集中说明整个包的职责，文件注释说明具体用途、主要处理内容和结果去向。复杂函数补充调用顺序、状态变化和失败边界。

## 命令入口 `cmd/code-learning`

包负责解析命令、组装依赖、调用应用用例并显示结果。各文件共享 `package main`。

| 文件 | 用途与结果去向 |
| --- | --- |
| main.go | 启动程序，调用命令处理并设置退出状态。 |
| command.go | 解析命令名称和选项，生成命令参数供分派使用。 |
| commands.go | 分派命令，处理默认选择、主题查询和结果输出。 |
| dependencies.go | 组装 SQLite、千问和文件服务，管理数据库连接。 |
| material_commands.go | 读取并输出指南和示例正文。 |
| open_example.go | 校验主题材料的本地路径，生成文件 URL。 |
| tables.go | 计算显示宽度、换行并输出项目和主题表格。 |
| cli_test.go | 验证命令与清理边界。 |
| default_project_test.go | 验证默认项目、主题及命令行为。 |
| example_paths_test.go | 验证材料路径和表格链接。 |
| output_test.go | 验证终端输出错误的传递。 |

## 应用包 `internal/app`

包负责项目清理、材料读取和项目指南拼装，并提供学习阶段共用的日志函数。

| 文件 | 用途与结果去向 |
| --- | --- |
| clean.go | 核对项目，隔离学习目录并删除登记，失败时处理恢复或报告残留。 |
| material_reader.go | 从 SQLite 读取主题材料快照，按主题或项目返回正文。 |
| project_guide.go | 使用项目、主题和指南快照拼装 Markdown，供 guide 展示及 learn 保存。 |
| logging.go | 记录阶段开始、结束、耗时和错误类型。 |

## 学习包 `internal/app/learn`

包负责从项目资料规划主题、生成材料、检查结果并保存。

| 文件 | 用途与结果去向 |
| --- | --- |
| learn.go | 接收依赖和项目路径，启动学习图并返回执行结果。 |
| learning_graph.go | 注册节点和条件边，执行学习图并汇总结果。 |
| learning_plan.go | 准备项目上下文，获取和校验主题计划。 |
| learning_material.go | 生成材料，校验映射，按需修复 Go 示例。 |
| learning_persist.go | 分配编号、改写路径、写入文件及快照，刷新项目指南。 |
| learning_prompt.go | 保存规划和材料生成指令，供千问请求使用。 |
| learning_graph_test.go | 验证学习图的空计划和失败路径。 |
| code_repair_test.go | 验证共享修复能力及学习写入前的修复流程。 |

## 修复包 `internal/app/fix`

包负责修复已有主题的示例并更新文件和数据库。

| 文件 | 用途与结果去向 |
| --- | --- |
| fix.go | 读取现有示例，调用修复器，替换文件并更新快照。 |

## 代码修复包 `internal/app/coderepair`

包提供 learn 和 fix 共用的 Go 示例编译、修复与复检能力。

| 文件 | 用途与结果去向 |
| --- | --- |
| code_repair.go | 收集编译诊断，调用修复模型，复检后返回修改正文。 |

## 接口包 `internal/app/ports`

包定义应用需要的存储、文件、模型等能力，由入口注入实现。

| 文件 | 用途与结果去向 |
| --- | --- |
| ports.go | 声明各用例使用的接口，供应用和适配器实现之间约定调用。 |

## 数据包 `internal/model`

包定义命令、应用与适配器共享的数据结构。

| 文件 | 用途与结果去向 |
| --- | --- |
| model.go | 定义项目、主题、计划、材料和修复请求结果。 |

## 数据库适配器 `internal/adapters/sqlite`

包通过 SQLite 保存和查询项目、主题及材料快照。

| 文件 | 用途与结果去向 |
| --- | --- |
| store.go | 打开数据库、管理表结构、查询及事务写入。 |
| clean_factory.go | 为清理流程创建只读预检或可写连接。 |

## 模型适配器 `internal/adapters/qwen`

包通过千问接口生成结构化计划、材料和修复结果。

| 文件 | 用途与结果去向 |
| --- | --- |
| config.go | 读取并校验本地配置，选择模型和密钥。 |
| client.go | 创建客户端并发送模型请求。 |
| agents.go | 定义规划和生成请求的 JSON Schema，解析工具调用结果。 |
| fix.go | 汇总编译诊断与源码，请求模型修复示例。 |
| client_test.go | 验证配置与客户端请求行为。 |

## 材料适配器 `internal/adapters/learningmaterials`

包校验和写入学习材料，提供 Go 示例编译与替换能力。

| 文件 | 用途与结果去向 |
| --- | --- |
| materials.go | 校验引用和路径，写入材料及项目指南副本。 |
| fix.go | 编译临时示例，检查原文件变化后替换正文。 |
| materials_test.go | 验证材料写入和路径边界。 |
| fix_test.go | 验证编译检查、错误分类和文件替换。 |

## 上下文适配器 `internal/adapters/projectcontext`

包识别项目语言并收集供模型使用的项目资料。

| 文件 | 用途与结果去向 |
| --- | --- |
| context.go | 收集文档、源码和主题记录，按预算裁剪后交给学习流程。 |

## 本地文件适配器 `internal/adapters/localfs`

包提供应用使用的本地文件操作。

| 文件 | 用途与结果去向 |
| --- | --- |
| os.go | 包装路径解析、文件读取和目录操作。 |

## 日志包 `internal/platform/logging`

包创建统一的终端日志器。

| 文件 | 用途与结果去向 |
| --- | --- |
| logging.go | 根据调试选项配置日志级别并写入指定输出流。 |
