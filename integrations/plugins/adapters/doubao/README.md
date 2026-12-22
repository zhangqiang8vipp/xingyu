# 豆包工作接入说明

豆包工作里「技能」负责方法、流程和触发规则，「插件/连接器」负责外部数据与操作，建议两者一起安装：

1. 新建技能：导入 `skills/xingyu-knowledge/`（入口 `SKILL.md`）。该技能仅在问题涉及 XINGYU 知识库资料时触发，不会对本地代码、终端命令、本地文件或闲聊误触发。
2. 添加连接器/MCP：URL 使用 `https://mcp.zhangwansen.click/mcp`，请求头 `Authorization: Bearer <你的 XINGYU PAT>`；`mcp.json` 仅作配置参考，具体字段以豆包工作版本为准。
3. 发布为插件时，把该技能与连接器绑定在同一插件下，团队成员安装插件后即可同时拿到 XINGYU MCP 工具和 search-first 调用策略。

注意：不要把 PAT 写进技能文件或提交到仓库。