---
name: xingyu-knowledge
description: 当问题涉及 XINGYU 知识库、项目文档、手册、章节、台账、规范、历史决策，或用户提到查知识库 / XINGYU 时使用；本地代码、终端命令、本地文件、实时网络、闲聊不要使用。
---

# XINGYU Knowledge Routing (Thin Skill)

## 触发边界
- 使用：问题涉及 XINGYU 中已沉淀的资料（手册、文档、章节、台账、规范、项目记录、历史决策、配置说明），或用户明确要求查 XINGYU / 知识库。
- 不使用：改本地代码、执行终端命令、部署、读本地文件、查实时网络、闲聊、计算、普通概念解释。
- 不确定时最多试一次 knowledge_search，未命中就停，不要反复换关键词。

## 最短路径
1. 已知 XINGYU 已连接时，优先直接调用 mcp__XINGYU__knowledge_search（实际工具名以当前工具列表为准）；句柄未加载时只用精确名搜一次，再用 execute_defer_tool，禁止用 XINGYU / 告警 / webhook 等泛词多轮 tool_search。
2. 需要当前项目生效的 MCP / 规则 / 技能配置时，先调用 agent_bootstrap_get(room, agent, include_content=true) 或读取资源 xingyu://bootstrap/current?room=&agent=&include_content=true 获取完整配置；默认不传只返回轻量 manifest（key/hash/source，skills 带 content_uri）。不要逐层扫描配置文档。四层优先级固定为 个人 > 项目 > 组织内部 > XINGYU 全局。
3. 云端技能用 xingyu://skill/<key>/SKILL.md?room=&agent= 按需读取；把 effective bundle 安装到当前项目 Agent 目录即可。
4. 已知 space_id 就带上；不知道就不带（搜索全部可读空间），不要为了拿 space_id 先扫目录。
5. 默认 detail='auto'：Top1 返回完整片段、章节路径 ast_path、行号 lines、space_id、document_id/chunk_id 和 snippet_complete。
6. 若 hits[0].snippet_complete=true，直接回答并标注标题 + ast_path + lines，不再调用 document_get。
7. 只有 Top1 被截断时，才用 document_get(mode='hit', chunk_id, before=0, after=0) 或提高 max_snippet_chars。
8. 只有未命中或问题太宽泛时，才回退 document_list / document_get(mode='section')；不要先拉 3 篇大纲再逐段读。
9. 多个独立问题并行发起 knowledge_search；结果够用就停，不做多余验证轮。
10. 本地资料只按已知路径直接 Read，禁止全目录递归 grep；本地只作可选补充，不放在主路径。

## 输出
- 引用格式：文档标题 + 章节路径 ast_path + 行号 lines。
- 不猜未命中的内容；没搜到就明确说没搜到。