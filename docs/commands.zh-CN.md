# 飞书 Bot 指令速查

[English](commands.md) · 简体中文 · [返回 README](../README.zh-CN.md)

群里要用飞书的提及功能选中机器人，不能只打出字面上的 `@Bot`。下表中的「项目 ID」「草稿 ID」「总结 ID」都是占位说明，实际填写 Bot 或工作台给出的标识。

## 项目群

| 指令 | 用途 |
| --- | --- |
| `@Bot /help` | 查看本群可用的命令。 |
| `@Bot /ticket 登录后页面超时` | 为本群绑定的项目生成工单草稿。确认卡片后才会新建或追加工单。 |
| `@Bot /summary` | 自动总结当前话题；没有话题时看本群近期消息。要求项目开启 `summary_history`，且飞书应用已获历史消息权限。 |
| `@Bot /summary 讨论文字` | 只总结这次提供的文字，不读历史。 |
| `@Bot /summary fill 草稿ID 补充内容` | 为总结行动产生的草稿补充信息。只有草稿发起人可以在来源群使用；未启用草稿提取时，在网页编辑草稿。 |
| `@Bot /summary show 总结ID` | 在来源群回看已保存的总结。基于话题历史生成的总结只能在原话题查看。 |

要把讨论变成工单，先在总结卡片里挑一条行动、补完草稿，再确认。总结和生成草稿都不会直接建单。

## 私聊

| 指令 | 用途 |
| --- | --- |
| `/help` | 查看私聊可用命令。 |
| `/ticket 项目ID 工单描述` | 在指定项目生成工单草稿。 |
| `/projects` | 列出你有权限且已绑定工作台的本地项目，不访问远端。 |
| `/projects 项目ID [游标]` | 查询该项目的远端记录。 |
| `/work [项目ID] [游标]` | 查询一个项目里分配给你的工作。只有一个可选项目时可以省略 ID。 |

这些[只读工作台查询](workbench-v1.zh-CN.md)只能在私聊使用。填写本地项目 ID，翻页时按 Bot 的提示输入命令。若部署仍使用旧的单工作台配置 `workbench_provider`，请照旧用 `/projects [游标]` 或 `/work [游标]`。

测试接入和运维命令另见[测试机器人绑定](feishu-pair.md)及[讨论总结与收件恢复](feishu-discussion-inbox.zh-CN.md)。

## 项目记忆（飞书，默认关闭）

将顶层和参与项目的 `memory.enabled` 都设为 true 后重启。在绑定群里真正 @Bot 使用以下命令。

- 项目负责人用 `/memory add decision 仅查询绑定的工作台` 提议记录。还支持 `knowledge`（知识）和 `open`（待定问题）。正文限 500 字，只提交适合全群查看的内容。
- 同一负责人须在五分钟内在原群 @Bot 并发送预览中的 `/memory confirm TOKEN`。重启后预览失效。讨论摘要不会自动成为决定。
- 用 `/memory find 工作台` 或 `查记忆 工作台` 按字面匹配现行决定和知识。用 `/memory list open` 列待定问题，`/memory show 1` 查看当前版本和来源消息编号。
- 列表按编号从大到小排列，每页最多十条。按提示翻页，例如 `/memory list open 12` 查看编号小于 12 的待定事项。
- 用 `/memory history 1` 从新到旧查看版本、UTC 时间、来源和过期标记，每页最多十版。按提示翻页，例如 `/memory history 1 4` 查看 v4 之前的版本。可见范围和来源展示规则与 `show` 相同。
- 负责人在原群用 `/memory resolve 1 只查绑定的工作台` 将待定事项 #1 转为决策。可在决策正文前加 `until YYYY-MM-DD` 指定有效期。核对原问题和拟定决策后，五分钟内按提示确认。若期间问题被修订，需重新发起。确认后编号和可见范围不变，该条退出 `list open`，历史中的旧版本仍标为 `open`。
- 负责人用 `/memory edit 1 新正文` 或 `/memory delete 1` 预览后另行确认。版本保存在 SQLite 中，删除时移除该条全部版本，无法撤回聊天消息或备份。

群记录仅在原项目原群可见。私聊只读，在 `/memory` 后加项目 ID。全局 `memory.defaults` 和项目 `memory.overrides` 支持 `group.lookup`、`direct.lookup`（read）及 `group.record`（preview）。设为 `off` 关闭该动作，项目设置优先。查询不调用外部模型。

### 共享集合与可选提示

两个已启用记忆且绑定群的项目可采用以下顶层配置。

```json
{"memory":{"enabled":true,"defaults":{"group.discussion":"suggest","group.ticket_draft":"cite"},"collections":[
  {"id":"mobile","owner_project":"android","bindings":[{"project":"android","group":true},{"project":"ios","group":false}]}
]}}
```

Android 群负责人可 @Bot 发送 `/memory publish mobile 使用版本标签`，核对受众后确认。请独立撰写适合共享的内容。两个项目的成员均可在私聊搜索，例如 `/memory ios find 标签`。只有 Android 群可以展示。维护项目必须允许群展示。共享读者看到集合和发布时间，看不到来源消息编号。仅维护群可修订或删除，修订沿用原受众。配置重启生效。取消绑定后不可读，新增目的地不获得历史权限，恢复原绑定会恢复访问。不要将项目或集合 ID 用于无关的新对象。

两种提示默认关闭，支持项目覆盖。真正 @Bot 时，`suggest` 在有决定的讨论总结后提示手动记录。`cite` 在群查询开启时为字段完整的工单预览引用一条匹配标题的现行记录。引用不进入工单字段或模型输入。

### 清单、数据快照和有效期

在绑定群中将下列参数接在 `/memory` 后。新增和修订与决定一样需要负责人确认。

| 示例 | 结果 |
| --- | --- |
| `add item release todo 检查导出` | 新增一条本地清单项。可用 `edit 1 release done 检查导出` 将编号 1 标为完成。 |
| `items release todo` | 统计匹配数与总数，按提示翻页，例如 `items release todo 11`。可选 `all`、`todo`、`done`。 |
| `add data export-latency ms 2026-12-25 1.50` | 保存十进制快照，记录指标、单位、观测日期和来源。 |
| `data export-latency ms 2026-12-25` | 精确匹配三项字段。多条观测提示核对，显示最近录入的十条。 |
| `add decision until 2027-03-31 采用试点流程` | 有效期包括该 UTC 日期。过期的决定与知识不再出现在搜索和列表中，按编号查看会标注过期。修订时需重填日期才能保留有效期。 |

清单名、指标名和单位不含空格。每页按当前权限和数据查询，并发修改后请重新列出。本地清单和观测不会替代实时工作台查询。搜索匹配全部空格分隔的词，不限顺序，决定优先，最多十条。在群中新发消息 @Bot 问「之前工作台怎么定的？」可检索「工作台」。不自动推断同义词。
