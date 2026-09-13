# RTK 安装包路径与执行链路

## 检查得到的反例

当前rtkBridge从bundle的import.meta.url推导../../resources/rtk，但Electron包实际Resources来自process.resourcesPath；此前YAML资源契约和包内文件存在不能证明运行时找到同一个二进制。前缀直接拼接未引用的文件名，Application Support/Program Files/带引号的路径会被shell分词。TASK_LABEL=value git status被改成rtk TASK_LABEL=value git status，环境赋值变成RTK参数。远程workspace还可能收到本机绝对路径，不能在远程执行。

现有rtkBridge测试主要检查字符串是否匹配本地复刻的regex，缺RTK时有条件不做关键断言，无法证明上述链路。需要调用实际实现、强制可控二进制发现并覆盖shell/远程边界，再用实际随包vendor二进制验证带空格路径和环境传递；Windows的字符串契约不冒充Windows实机。

拟修正只涉及已记录的安装包运行门禁，不用该缺陷归因zachary新会话无响应，不新增工具/远程权限/本机Docker。保留已有compound/unsupported命令行为，不能改变用户指定的绝对程序路径；远程不套本机RTK。

## 共享修正与实测

resource查找改为process.resourcesPath/rtk；开发vendor与已安装system fallback保持。调用使用实际所选shell：POSIX单引号转义、Windows Git Bash路径规范化、PowerShell调用运算符＋单引号转义；legacy cmd不冒用POSIX语法，保持原命令。简单环境赋值保留在调用前，无法可靠解析的引用赋值和显式绝对程序路径不重写。远程workspace在查找/前缀/标记前排除本机RTK；isRtkPrefixed匹配确切调用前缀，不再把整个目录下任意路径标为RTK。

新forced-availability invocation契约36项，加1项实际Mac二进制执行；与既有cleaner18项合计55通过。初始包含旧RTK测试的四文件109通过，但旧的regex复刻测试不作为新契约的证明。实际执行使用官方vendor/rtk/darwin-arm64/rtk，经临时Self App's resources/rtk符号链接由真实函数发现并POSIX shell启动；测试git接收器确认TASK_LABEL=self-fixture经实际RTK到达子进程，再exec系统git。tracking.db与收据仅写入测试自己创建的临时目录，结束后清理，不写正常Alma配置或跟踪数据库。没有Docker执行（测试supported表中的docker仅是字符串断言）。

新lint38537、strict types64141、fixture sh -n、git diff --check已终态退出0；最终全量72989与构建27071需继续按原handle核终态。上述Windows两种shell为字符串契约，不是Windows实机，不将本native POSIX子进程通过算作最新安装包GUI通过。工作树CLAUDE.md本轮286行已完整读取，先查看相关225记录，再记录本报告后修改既有运行模块；没有新增模型工具。

## goal44：最后源码门禁与打包复核

原全量72989已确认退出0；JSON43实际success=true、1521通过、0失败、12跳过、209文件。此结果早于最后的流式首词扫描修正，不冒充最终源码结果。首词解析不再展开全部参数，新增60000个参数的回归禁止调用matchAll；最新focused41264实际56通过（37条invocation契约、1条实际Mac RTK/子进程环境收据、18条cleaner）。最后源码的strict types81193、lint38159、build36605均已核原handle终态退出0，git diff --check退出0。

最后全量使用显式socket /Users/me/Library/Application Support/Alma/computer-use-9ac07830.sock，启动20842，报告/tmp/alma-been-tests44-20260914.json、日志/tmp/alma-been-tests44-20260914.log。启动前lsof确认自己的当前助手PID41881实际监听准确socket。尚未终态，不预报1522或将12项浏览器跳过算通过；运行期间不重启API41770及助手。

下一步在已全新frozen安装成功的隔离副本07yYNB同步最终源码，保留其独立依赖/vendor，重新正常构建、打包并检查资源/ASAR。旧goal36包不含当前CLI、Read/cleaner及RTK运行修正，不作为最终包证明。未执行本机Docker，未提交、推送、合并、发布或向Discord发送消息。

最后全量20842实际终态退出0；JSON44 success=true、1522通过、0失败、12跳过、209文件。native80817退出0，JSON44实际97通过、0失败、0跳过、14文件。fresh正常build51013、tui67547、server77685、computer-use-mcp73809均终态退出0，三个运行包语法检查通过；package/lockfile与源逐字一致。

从fresh目录使用正式锁定electron-builder26.0.12启动未签名/不公证/publish never的正常打包13332，输出/tmp/alma-been-package44-20260914.A2yv1r、日志/tmp/alma-been-package44-20260914.log。当前实际PID87674仍CPU活跃，尚未终态；不因collector耗时重启，也不算应用故障或最终包通过。

全量结束后API实测23个thread均无isGenerating；确认旧PID41770对应自己worktree/profile日志后正常SIGTERM，37296退出0、PID消失、23001监听消失，再启动最新独立实例。原续聊目标mtzzdu4oyx0desy18ni的原两条canonical消息SHA256为283727a2ad527b9e2adb0dfe804839d7671ca2debec01b1a842f25f6ca04cf74，持久化发送时间分别2026-09-13T15:42:03.807Z与15:42:14.180Z，待续聊核对前后保留。

## goal45：两个最新验收包终态与实际资源

正式锁定26.0.12的13332已按原handle核终态退出0，PID87672/87674消失、日志成功跳过本次显式禁用签名。它的最新app.asar为862096798字节；7个Resources内容hash（四个CLI、send-file/scheduler Skill、RTK）与fresh源码逐一相同，主程序/out/main/index.js与connected.html两项ASAR内容hash也相同。包内https-proxy-agent7.0.6/socks-proxy-agent8.0.5版本匹配。不是根据文件存在猜测打包终态。

保留原打包运行期间，使用已独立安装并验证的正式稳定26.16.1对照，严格allowMissingDependencies=false、不改变本分支package/lockfile/签名/发布配置；54082随后退出0，输出/tmp/alma-been-package45-comparison-20260914.cNIXJF。其app.asar865797776字节，同样7资源与2ASAR内容hash一致。其他平台可选二进制缺失警告不等于当前Mac arm64缺失，但也不作为Windows包证明。

两个包各用其自己的实际Contents/MacOS/Alma，以ELECTRON_RUN_AS_NODE=1运行-e，不启动Alma主程序或读取正常用户数据库：实际加载包内better-sqlite3、:memory: SELECT1、close，再实际加载alma-notifications列函数导出。50266（对照）和91248（锁定）均终态退出0；Electron38.7.2/Node22.21.1，通知导出12个函数。包内CLI也通过各自Electron执行threads --help，API明确指向不可达127.0.0.1:1仍退出0。实际锁定包Resources/rtk/rtk --version退出0、rtk0.29.0；其tracking位置只指向自建临时目录，最后清理该自造目录，没有正常Alma跟踪数据库写入。

这些证明最新Mac arm64未签名产物的资源、代码内容、原生模块与CLI运行，不证明安装包GUI、Windows跨机、签名/公证/发布。未绕过dev-only用户目录保护启动生产GUI；没有关闭或改动普通实例、使用Docker、提交/推送/合并/发布或向Discord发送消息。最新原生续聊终态与旧原文完整保留的证明另见229。

## v0.4.40：干净CI的真实执行前提

发布前静态复核确认，新增Mac arm64实际RTK用例明确要求vendor二进制存在，而现有Tests工作流仅ignore-scripts安装依赖，没有下载vendor。干净CI不能继承本机验收目录已有二进制；本次在unit执行前调用既有固定v0.29.0下载脚本，不改成缺资源时跳过。该用例此前在当前工作树执行git status并断言非空stdout，结果依赖工作树状态；改为在同一自造临时目录中建立独立Git仓库与明确未跟踪文件，保留实际Resources路径引用、真实RTK/子进程和隔离tracking收据断言。这里是发布前发现的测试前提缺口，不声称已有线上产品故障或已观测到远端CI失败。
