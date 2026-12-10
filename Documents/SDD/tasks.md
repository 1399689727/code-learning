# 项目任务清单

本文件是 Code Learning 项目唯一的实施任务清单。任务关联已确认规格；验证记录只写实际执行结果。

## 已完成

### SDD-001：建立 Go 项目与 SDD 启动骨架

- 目标：建立项目规则入口、Go 命令骨架及 SDD 文档入口。
- 验收条件：Go module、命令入口和项目 SDD 文档存在。
- 结果：文件已建立；尚未执行构建验证。

## 待办

### SDD-002：实现 SQLite 与 CLI 学习清单管理

- 规格： [系统规格](specs/system-baseline.md)
- 目标：一次性导入现有两份 Markdown 清单，后续用 CLI 查看和维护 SQLite 中的主题状态。
- 步骤：完成 schema 和 Markdown 解析；实现事务迁移及核对；核对成功后删除输入 Markdown；实现列表、详情、搜索、标记已学会和撤销；实现 skill 共用 JSON 写入入口并更新 Code Learning skill；更新 README 与验证记录。
- 验收条件：满足系统规格列出的数据迁移、重复迁移、CLI 操作和数据库忽略要求。
- 状态：需求已确认，待实现。

