# XINGYU MCP 插件隐私说明

- 插件本身不收集、不上传任何遥测数据。
- 认证优先使用 OAuth 2.1：授权码、访问令牌和刷新令牌由 XINGYU 认证服务与所用客户端管理；如手动配置了 PAT，PAT 仅保存在客户端的本地插件或 MCP 配置中。
- 所有认证请求都发往 `https://zhangwansen.click` 的 OAuth 端点；工具请求发往 `https://mcp.zhangwansen.click/mcp`。
- 检索词、文档 ID、片段展开等请求会发送到用户自行配置的 XINGYU MCP 服务端，用于返回用户有权访问的知识库内容。
- 数据存储、访问控制和删除规则以所连接的 XINGYU 服务端及其运营方说明为准。
- 不要把 PAT、OAuth 令牌或刷新令牌提交到 Git 仓库或分享给他人。