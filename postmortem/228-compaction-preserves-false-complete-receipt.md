# 二次工具压缩保留错误完整性回执

## 实机反例

隔离 Alma 原生GUI会话 `mtzyjijbf77fkcojqsn` 使用本周引用，不提供来源thread id或归档路径。模型自行发现三份 BEEN-CROSS37 待核对原文，分类和项目归属正确；但读取归档只用了grep/sed摘录，最终声称三篇逐字读完、6/6消息完整覆盖。原生GUI与规范API都能看到这一错误声明，不能作为无干预全文召回通过。

规范存储的七次Bash工具结果中，五次stdout含外层compaction标记，但其stdoutComplete仍为true。其中三原文全文读取、归档grep以及过滤输出都存在这一矛盾。没有打印原文或私人记忆正文，只核对命令、完整性标志和覆盖聚合。

## 根因与共享修正

Bash工具在第一层clipOutputForModel后生成完整性回执。随后通用cleanToolResult再次压缩字符串，但原样保留布尔回执，导致模型收到“片段文本+完整=true”。后台BashOutput的Truncated标志有同样风险。

通用cleanValue对象处理现在比较最终输出与规范化源字符串：若stdout/stderr被清理层改变，已有Complete置false、已有Truncated置true。只更新现有布尔字段，不新增输出schema字段，不识别标记文本、不猜模型/provider。ANSI与换行规范化本身不算丢失；已有不完整标志绝不反向恢复。二进制块和exact Read路径仍保持原样。

compaction标记明确声明模型可见覆盖不完整；归档全部Read页才支持全文覆盖，grep/sed仅支持摘录覆盖。CLI全文页和JSON也将源分页与外层工具覆盖分开，JSON用sourceTextTruncated代替无范围的truncated=false。共享召回说明同样禁止用保留下来的END标记宣称逐字读取。

## 当前验收边界

最新两个focused文件25项通过，包括归档可用/不可用的EOF反例、前台/后台/其他compact工具的嵌套stdout/stderr回执、ANSI规范化、不凭空添加字段、旧不完整标志保留及exact Read不变。最终严格types72702、lint4959、构建96777终态退出0，构建renderer为1m18s。

早期全量24420终态退出0，1467通过、0失败、12跳过、206文件，但启动早于最后4个回执回归用例，因此不是最终门禁。最终全量64151在多次观察同一handle后终态退出0；JSON41b success=true、1471通过、0失败、12跳过、206文件。完整性回执新用例和原生helper并发ping包含在本次扫描；Chrome Relay交互12项仍未通过。全量执行期间未重启被原生并发用例使用的helper，没有因观察超时重启。

确认owned隔离PID15594没有生成后正常停止，端口和进程均消失才启动最新build41b，exec37296、profile仍为V2SuYv。真实原生GUI新会话 `mtzzdu4oyx0desy18ni` 使用同一个本周引用和自然语言要求，没有提供原文id、归档位置或完成分类。模型生成进行中；须核对最终工具回执、全文实际覆盖和GUI结果，不能提前记为通过。普通worktree只保留用户既有tsbuildinfo修改，未停止普通实例。

## goal42：最终源码实机全文召回终态

最新原生运行PID41770，独立profile确认仍为V2SuYv。新会话终态为2条规范消息（真实user＋assistant）、isGenerating=false。共16工具调用：来源发现/帮助/格式核对、3次原文全文Bash、3次Read归档；没有Task、cron、写文件或外发调用，也未读取其他旧线程正文。没有人工拒绝原因教路径、没有提供来源id或归档路径。开始的两次压缩搜索和三次压缩全文Bash真实stdoutComplete均为false，未裁剪stderr仍为true，证实修正作用于真实model-context链路。

模型自行调用Read读取既有三份归档92a4d3210c68/e437f54cdf5a/789b0ebea2e5：均offset1，limit130/125/125；每份119行，分别4958/4956/4975字符，输出与规范化磁盘归档逐字符完全相同，无续读页。独立来源API核对每线程2条消息、hasMore=false、missingRows=0；每条原始消息的id及全部text parts均完整出现在相应归档。不是靠END标记或模型自述证明覆盖。

原生GUI实际显示最终A09-10本周完成、B09-12仅承诺次日处理/无完成证据、C09-02完成而09-13补录；A/C归属验收项目1，B归属项目2，原对话引用对应正确source id。最终披露仅覆盖命名记录集，不等于全数据库或标题不匹配来源。此命名自造记录集的无人工路径纠正全文召回通过，不扩大成所有模型/provider、Windows跨机或全目标通过。

本次另外观察到CLI discovery低效：threads --json仍输出plaintext，threads --help被误当limit=NaN发出请求，模型几次jq格式诊断失败后自行修正并最终用scoped search找到三来源。这不是全文Read修复回退，但仍有可安全推进的CLI契约缺陷，需独立回归修正，不能仅靠提示词掩盖。16次工具调用不是16次工具模型/标题请求。

本缺陷不是zachary新会话无响应的已证根因；本次快照仍缺失。Windows、其他连接应用、全部后台任务类型及发布验收仍未完成。没有commit、push、发布或外发Discord消息。
