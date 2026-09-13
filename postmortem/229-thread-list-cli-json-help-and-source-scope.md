# 线程发现 CLI 的 JSON、帮助与范围契约

## 原生验收发现的反例

goal42真实Alma会话在自行核对BEEN-CROSS37来源时，threads --json输出plaintext，jq报格式错误；threads --help被parseInt当作limit=NaN并发起真实API请求，仍输出列表。--workspace也被忽略。模型最终自行改用scoped search并全文读取正确，但共16个工具调用，不应靠提示词掩盖CLI错误契约，也不把16工具误当16次工具模型/标题请求。

## 修正

threads现在校验limit/--all/--json/--project，支持等价--workspace；帮助不请求服务端，未知/重复/冲突参数在请求前拒绝。现有API返回visible线程集合，客户端先按真实workspaceId筛选再限量，兼容旧服务端忽略查询参数的现状。JSON是真正的元数据数组，只投影已知字段，不带message bodies或任意metadata。普通列表明确显示selected/visible数，未列全时提示--all；visible主线程集合不冒充external/cron集合或原文覆盖。search --help也只输出本地帮助，不发请求。

## 证据及边界

真实Node＋HTTP CLI回归三文件27通过，其中新增列表13项：JSON有效/无私密正文、筛选先于limit、workspace别名、all/未列全提示、帮助零请求、7种非法/冲突参数零请求。最新运行Alma API独立验证项目1的--project/--workspace都返回同样3条元数据，所有workspaceId正确，没有messages/metadata；将API指向不可连接端口1时help仍成功。没有输出旧线程正文。

node --check和git diff --check退出0。新CLI lint58870终态退出0；strict types46058、最后全量63401、构建5978经原handle核对仍在运行，必须核终态；不要用前一版1471通过冒充包含本CLI修复的最后全量结果。goal42已完成的无人工路径纠正全文召回证据见228，但本CLI随后修正，后续应以最新CLI补测多轮并保留前后版本边界。Windows/new P0 snapshots/其他运行任务/连接App语义/发布门禁仍未完成。没有发布或外发。

goal43再次核对终态：types46058、build5978、full63401均退出0，JSON42 success=true、1484通过/0失败/12Chrome Relay跳过/207文件。之后RTK运行路径另有修正，不能把本次1484作为包含RTK修正的最后源码门禁。系统时间已经跨至北京时间09-14，新建“本周”将进入下一窗口；goal42引用的09-07至09-14范围是原消息中已冻结的范围，不能在续聊时无声替换为新周。

## goal44：最新代码真实续聊与来源元数据

最新源码完整门禁见230：1522项全量通过、97项原生SQLite通过，12项Chrome Relay交互仍跳过。全量终态、确认自己的API无生成、旧实例正常退出并监听消失后，启动最新PID89178/exec78527，独立profile仍V2SuYv，日志/tmp/alma-been-runtime44-20260914.log。没有启动生产安装包GUI或停止普通用户实例。

通过真实原生输入框在原thread mtzzdu4oyx0desy18ni发送BEEN-CONTINUE44：沿用上条已冻结09-07至09-14不含/Asia Shanghai范围，只用现有CLI来源元数据重新核对3个待核对原文的标题与所属项目，不提供来源ID、不重读正文、不写索引、不调私人记忆/外部渠道/任务/子代理。真实DeepSeek自行发起两项Bash：全局标题搜索及两个已发现项目内的同一搜索，均经原生Allow once批准。真实exitCode均0、stderr均空、stdout均Complete；没有前版JSON错误和重试。实际canonical本轮只有这2项Bash，不以插件状态栏Tools累计值作为本轮调用数。

独立API终态isGenerating=false、4条消息；新human发送时间2026-09-13T16:23:41.981Z（本地09-14 00:23），assistant16:23:58.277Z。前两条canonical消息SHA256仍283727a2ad527b9e2adb0dfe804839d7671ca2debec01b1a842f25f6ca04cf74，和重启前/续聊前逐字相同，持久化发送时间未改变。实际GUI仍显示原回答、09-14日期分界、第二轮成功回答和可编辑输入框。A/C元数据属于验收1、B属于验收2；回答明确保留原日期窗口，三分类正确，没有按今天新一周把A改为未完成。

此处证明Mac独立原生Alma的真实上游续聊、最新CLI元数据链路及旧历史保留，不是Windows/跨办公机器、所有provider、任意未知无响应故障或安装包GUI证明。新zachary两份快照仍未收到，目标消息没有附件；精确文件名搜索Downloads与/tmp未发现alma snapshot归档，不将9月10日旧zip冒充本次证据。Sentry当前errors/replays配额暂停仍在实际页面确认。未提交、推送、合并、发布或回复Discord。
