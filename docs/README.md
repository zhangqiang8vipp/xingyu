# XINGYU 文档总索引

> 按「现行唯一基准 → 专题指南与运维 → 规划与历史留档」分层导航，方便快速找到权威入口。

---

## 1. 现行唯一基准（开发必读）

- [双端「工作室」统一设计系统与协作规范](design/XINGYU-STUDIO-DESIGN-SYSTEM.md) — 颜色、排版、头像、仅在室可 `@`、Q&A 问答卡与 Diff2Html 审阅规范
- [v15 预览基线 HTML](design/2026-12-23-desktop-warroom-people-v15.html) & [排版源基准 xingyu-people.html](design/xingyu-people.html)
- [团队协作与三端开发基线（TEAM_STATE）](TEAM_STATE.md) — 现行 `engine/` + `site/` + `desktop/` 三端架构基线（第 7 节）与 2026-11-18 历史快照（第 1–6 节）

---

## 2. 使用指南与集成（`guides/`）

- [工作室（Studio）协作与会话指南](guides/2026-12-23-agent-desk-guide.md) — DM / 群聊 / 任务 / 问答 / 引用及 REST 与 MCP 契约明细
- [Agent 接入规范 v1](guides/agent-integration-v1.md) — 外部客户端接入约束
- [项目引导与整理员](guides/2026-12-23-agent-project-bootstrap-and-curator.md) — 新项目初始化与知识飞轮整理说明
- [写作与组件展示指南](guides/xingyu-writing-showcase.md) — 文章写作与受校验文档块示例
- [文档组件 MCP 指南](guides/ai-document-blocks-mcp.md) — AI 写入结构化文档块协议
- [国密端到端加密手册](guides/e2ee-guomi-manual.md) — SM2/SM4 相关配置与使用说明

---

## 3. 运维、性能与评估

- [`runbooks/`](runbooks/) — 部署、数据库迁移回滚演练与生产 E2E 冒烟手册
- [`performance/`](performance/) — 消息虚拟化、会话压测、Token 节省与指标看板记录
- [`eval/`](eval/) — 检索评测集与评估说明

---

## 4. 规划与历史留档（只读追溯）

> 以下目录用于方案追溯与验收留证，不作为现行开发的默认入口。

- [`plans/`](plans/) — 持续演进的总规划与早期阶段性方案
- [`reviews/`](reviews/) — 历史评审结论与 `evidence/` 验收截图
- [`releases/`](releases/) — 早期 RC 发布清单与检查记录
- [`agent-tasks/`](agent-tasks/) & [`agent-reports/`](agent-reports/) — 早期 Sprint 01 分工任务与报告留档
