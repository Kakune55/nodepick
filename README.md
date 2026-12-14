# NodePick

NodePick 是一个用 Go 编写的代理节点测速工具。它结合网页响应和下载速度给出综合排名，也可以单独查看网页、视频和省流推荐。无需启动 Clash，不修改系统代理或当前选中的节点。

## 快速开始

安装 Go 1.26.1 或更高版本，在项目目录用 PowerShell 运行以下命令。

~~~powershell
go build -o nodepick.exe .
.\nodepick.exe
~~~

程序会优先读取环境变量 `NODEPICK_SUB`，再查找本机 Clash Verge 配置。也可以按 `s` 粘贴订阅链接或文件路径。支持 Clash YAML、节点列表、URI 和 Base64 订阅，不会展开远程 provider。

1. 按 `Enter` 预览节点和预计流量。按 `Tab` 切换模式，再按 `Enter` 开测。
2. 在结果页按 `Tab` 切换榜单，按 `/` 搜索，用方向键查看节点详情。
3. 按 `d` 单独复测选中节点，按 `r` 重测整组，按 `q` 退出。

## 怎么看结果

交互界面默认使用综合模式。先测冷、热连接和小文件加载，再对最多 64 个节点各下载两次 1 MiB。综合排名取网页分和下载分的调和平均，兼顾打开页面和连续播放视频的体验。

前 5 名自动进行四连接复测，结果计入下载分并重新排名。表格中的 **MiB/s** 是第三轮单连接速度，详情中的 **Mbps** 是四连接合计速度。手动按 `d` 复测只供对照，不改排名。

**按量计费时请先看预览。** 以 61 个节点为例，综合模式最多读取 297.25 MiB 正文，其中四连接复测最多占 160 MiB。可切换到省流模式，或用 `-deep 0` 关闭自动复测。倍率从节点名估算，实际扣费以服务商账单为准。

## 命令行

选项放在订阅路径之前。纯文本模式加 `-dual` 使用与交互界面相同的综合测试。

~~~powershell
# 只解析订阅并估算流量
.\nodepick.exe -dual -dry-run .\sub.yaml

# 只测名称匹配的节点
.\nodepick.exe -cli -dual -filter '日本|新加坡' .\sub.yaml

# 导出结果，跳过四连接复测
.\nodepick.exe -dual -deep 0 -json .\sub.yaml > results.json

.\nodepick.exe -h
~~~

订阅链接可能包含访问令牌。建议通过交互界面输入，避免写入命令历史。请勿提交个人配置和测速结果。

## 开发

运行 `go test ./...` 和 `go vet ./...` 检查代码。测试使用本地服务，无需真实订阅。

基于 [Mihomo](https://github.com/MetaCubeX/mihomo) 和 [Bubble Tea](https://github.com/charmbracelet/bubbletea) 构建，采用 [GPL-3.0](LICENSE) 许可。
