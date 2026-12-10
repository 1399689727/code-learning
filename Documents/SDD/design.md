# 技术设计

## 当前骨架

`cmd/code-learning/main.go` 是暂时不执行操作的空入口。SQLite、Markdown 解析和 CLI 行为尚未实现。

## 已确认的目标数据流

1. 用户显式运行一次性迁移命令。
2. 程序读取两份 Markdown，解析项目与主题，并先执行完整性检查。
3. 在 SQLite 事务内写入 schema 和数据；提交后重新读取数据库核对记录数量及关键字段/关联。
4. 只有写入及核对均成功时才删除原 Markdown；任何失败都保留原文件并报告错误。
5. 后续 CLI 命令只访问 SQLite；无参数时查询待学习主题。
6. Code Learning skill 通过 `projects` 和 `list --json` 读取中央记录以去重；生成学习材料后，将主题编码为统一 JSON，通过 CLI 的 `topic add --json` 提交。CLI 校验字段、生成稳定 ID 并写入 SQLite。skill 不更新已移除的中央 Markdown 清单，也不直接写 SQL。

重复迁移必须在开始写入前识别数据库已有初始化数据并报错，不执行覆盖。

## 尚待实现设计

- 选择并记录 SQLite Go 驱动及其构建依赖。
- 定义事务失败、重复 ID、重复主题名称和部分无效记录的具体错误行为。
- 确认缺失字段策略后，细化 schema 必填约束与导入校验。
- 固定 CLI 参数解析库（若确有必要）及输出格式；优先评估标准库是否足够。

## 统一主题写入格式

契约见 [topic-record.v1.json](topic-record.v1.json)。数组用于可重复的源码位置、指南和脚本路径；新主题状态由写入命令设为待学习，ID 由 CLI 生成并回显。

