# 目标架构

## 数据边界

- SQLite 是迁移完成后的唯一运行时数据源，数据库文件位于项目根目录并加入 `.gitignore`。
- 输入 Markdown 只用于一次性迁移；迁移命令在事务提交并完成数据核对后删除两份输入文件。
- 迁移重复执行时返回错误，不覆盖或重置现有数据库。

## 数据实体

- `projects`：项目 ID、语言、名称、本地路径。
- `topics`：稳定 ID、主题字段和学习状态；不包含学习时间。
- `topic_projects`：主题与相关项目的多对多关联。
- 首次来源项目由主题记录指向一个项目，相关项目集合由关联表表示。

具体 ID 类型、字段约束、索引和删除策略在实现设计中细化；避免将路径或备注等文本字段丢失。

## Go 包职责

- `cmd/code-learning`：解析命令并组装依赖。
- `internal/app`：协调列表、详情、搜索、状态修改和一次性迁移用例。
- `internal/storage/sqlite`：SQLite schema、查询和事务。
- `internal/importer/markdown`：解析两份 Markdown 并生成导入数据。
- Code Learning skill：按统一的版本化 JSON 记录格式调用 CLI 的主题写入命令，不直接连接数据库。

导入器负责解析，不直接删除源文件；迁移用例负责校验写入结果，再执行源文件删除。业务层不耦合 SQLite 驱动。

CLI 与 skill 共用数据契约见 [topic-record.v1.json](topic-record.v1.json)；Go 结构体负责解析和必填校验，SQLite 使用关系表持久化。

