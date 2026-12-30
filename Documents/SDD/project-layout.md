# Go 包与文件职责

本文按包级和文件级说明当前源码的用途。包注释集中说明整个包的职责，文件注释说明具体用途、主要处理内容和结果去向。复杂函数补充调用顺序、状态变化和失败边界。

## 命令入口 `cmd/code-learning`

包负责解析命令、组装依赖、调用应用用例并显示结果。各文件共享 `package main`。

| 文件 | 用途与结果去向 |
| --- | --- |
| main.go | 启动程序，调用命令处理并设置退出状态。 |
| command.go | 解析命令名称和选项，生成命令参数供分派使用。 |
| commands.go | 分派命令，处理默认选择、主题查询、Analyze 结果和输出。 |
| dependencies.go | 组装 SQLite、千问和文件服务，管理数据库连接。 |
| material_commands.go | 读取并输出指南和示例正文。 |
| open_example.go | 校验主题材料的本地路径，生成文件 URL。 |
| tables.go | 计算显示宽度、换行并输出项目和主题表格。 |
| cli_test.go | 验证命令与清理边界。 |
| default_project_test.go | 验证默认项目、主题及命令行为。 |
| example_paths_test.go | 验证材料路径和表格链接。 |
| output_test.go | 验证终端输出错误的传递。 |
| analyze_cli_test.go | 验证 Analyze 参数、帮助、Qwen 配置定位、逐文件摘要和 SDD 备份输出。 |

## 应用包 `internal/app`

包负责项目清理、材料读取和项目指南拼装，并提供学习阶段共用的日志函数。

| 文件 | 用途与结果去向 |
| --- | --- |
| clean.go | 核对项目，隔离学习目录并删除登记，失败时处理恢复或报告残留。 |
| material_reader.go | 从 SQLite 读取主题材料快照，按主题或项目返回正文。 |
| project_guide.go | 使用项目、主题和指南快照拼装 Markdown，供 guide 展示及 learn 保存。 |
| logging.go | 记录阶段开始、结束、耗时和错误类型。 |

## 项目选择包 `internal/app/projectselection`

包统一解析项目绝对路径、登记 ID 和登记名称，并校验登记路径。

| 文件 | 用途与结果去向 |
| --- | --- |
| selector.go | 按绝对路径、精确 ID、唯一精确名称顺序解析项目。 |
| selector_test.go | 验证 ID 优先、名称歧义、相对路径拒绝和失效登记路径。 |

## 项目分析包 `internal/app/analyze`

包协调 Analyze 的标准输入、结构化模型请求、源码校验、SQLite 快照和项目副本同步。

| 文件 | 用途与结果去向 |
| --- | --- |
| analyze.go | 校验项目和源码，装配 Analyze 阶段并按 SDD、comment 顺序调用阶段实现。 |
| sdd.go | 生成并校验完整项目 SDD，复用检查点，保存 SQLite 快照后同步目录。 |
| comment.go | 并发生成源码注释，复用逐文件检查点，验证源码后保存快照并安全写回。 |
| correction.go | 请求注释纠正、组装并校验候选；保存快照前核验输入源码 hash。 |
| references.go | 校验 SDD 文档的源码引用，并在引用无效时收集证据、请求一次纠正和复验。 |
| clean.go | 按阶段清理 SDD 快照或恢复源码 before 内容，保护用户修改的文件。 |
| analyze_test.go | 保存 Analyze 测试替身、共享 fixture 和入口/组合场景测试。 |
| analyze_sdd_test.go | 验证 SDD 生成、源码依据校验、上下文限制、目录备份和检查点恢复。 |
| analyze_comment_test.go | 验证注释纠正、请求预算、失败边界、超时和并发行为。 |
| comment_stability_test.go | 验证大文件注释列表组装、截断预算、混合错误共用预算和注释期间源码并发修改拒绝。 |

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
| annotation.go | 在内存中传递单次注释请求的候选与纠正反馈，不参与日志或数据库序列化。 |

## 数据包 `internal/model`

包定义命令、应用与适配器共享的数据结构。

| 文件 | 用途与结果去向 |
| --- | --- |
| model.go | 定义项目、主题、计划、材料和修复请求结果。 |
| analysis.go | 定义 Analyze 的文档、源码、注释决策、检查点、文件快照和运行数据。 |

## 数据库适配器 `internal/adapters/sqlite`

包通过 SQLite 保存和查询项目、主题及材料快照。

| 文件 | 用途与结果去向 |
| --- | --- |
| store.go | 打开数据库、创建 Store 并关闭连接。 |
| schema.go | 创建当前版本所需的表和索引；已有表列结构不自动升级。 |
| projects.go | 登记和列出项目，清理项目的 Learn 数据。 |
| settings.go | 读取和更新默认项目、默认主题。 |
| topics.go | 登记、查询和更新主题，处理主题 ID。 |
| materials.go | 读取、更新和校验学习材料快照。 |
| analysis.go | 保存 Analyze 运行和文件 before/after 快照，读取最近运行以复用或重放。 |
| analysis_checkpoints.go | 保存、读取已校验的 Analyze 阶段检查点，供中断后续跑。 |
| analysis_attempts.go | 保存 Analyze 执行历史、阶段进度和脱敏 CodeGraphy 修复事件。 |
| analysis_test.go | 验证快照正文读取和项目删除级联。 |
| clean_factory.go | 为清理流程创建只读预检或可写连接。 |

## 模型适配器 `internal/adapters/qwen`

包通过千问接口生成结构化计划、材料和修复结果。

| 文件 | 用途与结果去向 |
| --- | --- |
| config.go | 读取并校验本地配置，选择模型和密钥；comment 阶段独立温度和显式输出上限默认值。 |
| client.go | 创建客户端并发送模型请求，关闭 SDK 隐式重试。 |
| learning_agents.go | 定义学习规划和材料生成请求的 JSON Schema，解析工具调用结果。 |
| analyze.go | 定义 Analyze 的 SDD 路径、源码引用及注释列表结构化请求契约；comment 请求携带行号源码、低随机度和显式输出上限。 |
| request.go | 发送共享模型请求，校验工具调用和响应，并处理超时与截断错误。 |
| annotation_correction.go | 在 HTTP 边界计量 Analyze 注释纠正请求字节预算，超限时用可无损重建差异，失败候选仅留内存。 |
| learning_fix.go | 汇总编译诊断与源码，请求模型修复学习示例。 |
| client_test.go | 验证配置、客户端请求行为、comment 参数 profile 和截断安全诊断。 |
| annotation_correction_test.go | 验证纠正字节预算、无损差异重建、响应隔离、无隐式重试和配置默认值/边界。 |

## 项目分析适配器 `internal/adapters/projectanalysis`

包提供 Analyze 用例使用的 Go/Python 项目扫描、token 校验和安全写回能力。

| 文件 | 用途与结果去向 |
| --- | --- |
| source.go | 跳过依赖和生成文件，读取源码，校验非注释 token，并原子替换项目内文件。 |
| comment_insert.go | 把模型注释列表确定性组装进源码：行号插入/替换、缩进对齐、指令/许可证/cgo/docstring 保护。 |
| sdd_tree.go | 将旧 SDD 目录 rename 到同级时间戳备份，并从 SQLite 快照重建新目录。 |
| references.go | 用 Go/Python AST 校验 SDD 源码引用符号。 |
| source_test.go | 验证扫描排除、Go/Python token 与 docstring 保留、符号链接边界。 |
| comment_insert_test.go | 验证插入/替换、缩进、多条目排序、保护规则、docstring 防降级和代码逐字保留。 |
| sdd_tree_test.go | 验证目录备份、快照匹配、替换和符号链接安全边界。 |
| references_test.go | 验证 Go/Python 源码符号存在性。 |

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
