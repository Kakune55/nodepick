# NodePick

NodePick 是一个用 Go 编写的代理节点测速工具。它结合网页响应和下载速度给出综合排名，也可以单独查看网页、视频和省流推荐。无需启动 Clash，不修改系统代理或当前选中的节点。

## 快速开始

安装 Go 1.26.1 或更高版本，在项目目录用 PowerShell 运行以下命令。

~~~powershell
go build -tags no_easytier,no_zerotier -trimpath -ldflags '-s -w' -o nodepick.exe .
.\nodepick.exe
~~~

交互界面优先使用命令行指定的订阅，其次是 `NODEPICK_SUB`。未指定时，自动查找 Clash Verge Rev 生成的 `clash-verge.yaml`：Windows 查 `%APPDATA%`，macOS 查 `~/Library/Application Support`，Linux 查 `$XDG_DATA_HOME`（默认 `~/.local/share`）、用户配置目录和 Flatpak 数据目录。

找不到时，再查用户配置目录和 `~/.config` 下 `mihomo`、`clash` 的 `config.yaml` 或 `config.yml`。按 `s` 可改用订阅链接或文件路径。支持 Clash YAML、节点列表、URI 和 Base64 订阅，不会展开远程 provider。

1. 首页 `p` 选择本地配置，`F2` 选择出站网卡，`←→` 或 `Tab` 切换档位（Lite / Standard / Heavy / Max），`b` 切换预算。`Enter` 预览，再按一次开测。
2. `1–5` 切榜，`/` 搜索，`Enter` 查看详情，`↑↓` 切换节点。
3. `v` 手动四路验证（额外最多 32 MiB，不计分），`r` 重测，`q` 退出。

指定网卡后，节点域名通过该网卡使用阿里 DoH（223.5.5.5）解析。选回「系统默认」恢复原解析方式。

`p` 列出 Verge 运行配置和已缓存的订阅。订阅名来自 `profiles.yaml` 的 `items[].name`，`[当前]` 表示该项的 `uid` 与 `current` 一致。选择只影响 NodePick 本次测速。

## 怎么看结果

抖动（ms）取相邻热连接响应时间差的绝对值均值。下载波动以百分比显示，`↗` 表示仍在加速，`?` 表示采样不足，`–` 表示未测或下载失败。

交互界面默认选中 Standard。四档默认全员测网页（每节点 32 KiB），首轮响应失败也能参加。设置预算后按可用流量缩减名额。

| 档位 | 单路下载 | 单路深测 | 61 个节点的正文上限 |
|---|---:|---:|---:|
| Lite | 4 × 512 KiB | — | 3.91 MiB |
| Standard | 8 × 1 MiB | — | 9.91 MiB |
| Heavy | 16 × 1 MiB | 3 × 4 MiB | 29.91 MiB |
| Max | 24 × 1 MiB | 6 × 4 MiB | 49.91 MiB |

四档使用相同的网页测试目标和评分公式。综合分为网页 65%、下载 35% 的加权调和平均。网页分由冷连接（10）、热连接（35）、抖动与有效样本数（20）、首字节（20）和加载耗时（15）组成。下载分由速度（75）、稳定性（17）和首字节（8）组成。缺少波动数据时稳定性取半分。

Heavy 和 Max 深测优先覆盖综合第一、仍在加速和后段高速的节点。速度仍在上升时标记「未跑满」。`-deep 0` 跳过深测。

本地缓存最近七天的下载分和时间，用于轮换候选。订阅与节点以哈希标识。`-no-history` 关闭缓存。

## 命令行

选项放在订阅路径之前。纯文本模式加 `-dual` 使用与交互界面相同的综合测试。

~~~powershell
# 只解析订阅并估算流量
.\nodepick.exe -dual -dry-run .\sub.yaml

# 只测名称匹配的节点
.\nodepick.exe -cli -dual -filter '日本|新加坡' .\sub.yaml

# 限制正文预算并导出结果
.\nodepick.exe -dual -budget 16 -json .\sub.yaml > results.json

.\nodepick.exe -h
~~~

订阅链接可能包含访问令牌。建议通过交互界面输入，避免写入命令历史。请勿提交个人配置和测速结果。


## 算法

NodePick 当前四个档位统一采用**加权调和平均评分算法**：

$$
S=\left(\frac{0.65}{W}+\frac{0.35}{D}\right)^{-1}
$$

其中，$W$ 为网页体验分，$D$ 为下载体验分，满分均为 100。

### 网页体验分

$$
W=
\frac{10}{1+\frac{\max(0,\,C-300)}{1500}}
+\frac{35}{1+(\frac{\max(0,\,H-50)}{220})^2}
+\frac{20R}{1+(\frac{J}{40})^2}
+\frac{20}{1+\frac{T}{400}}
+\frac{15}{1+\frac{L}{900}}
$$

### 下载体验分

$$
D=
\frac{75V}{V+2}
+\frac{17}{1+(\frac{P}{80})^2}
+\frac{8}{1+\frac{F}{750}}
$$

### 参数说明

| 符号 | 指标 | 单位 |
| --- | --- | --- |
| $C$ | 冷连接延迟 | ms |
| $H$ | 热连接延迟 | ms |
| $J$ | 响应抖动 | ms |
| $R$ | 热连接有效采样比例 | 0～1 |
| $T$ | 网页首字节时间 | ms |
| $L$ | 网页加载耗时 | ms |
| $V$ | 持续下载速度 | MiB/s |
| $P$ | 下载波动率 | % |
| $F$ | 下载首字节时间 | ms |

其中 $(x)\_+=\max(0,x)$。

特殊情况：

- 冷连接重试成功，该项得分减半。
- 无有效冷、热连接或抖动数据，对应项不得分。
- 无下载波动数据，稳定性取 8.5 分。

核心思想大概是：**轻罚慢启动，重视持续响应，奖励稳定高速，抑制严重偏科。**

但是不算很严谨，如果你发现了更好的公式，欢迎提交 PR。

## 开发

运行 `go test ./...` 和 `go vet ./...` 检查代码。测试使用本地服务，无需真实订阅。

基于 [Mihomo](https://github.com/MetaCubeX/mihomo) 和 [Bubble Tea](https://github.com/charmbracelet/bubbletea) 构建，采用 [GPL-3.0](LICENSE) 许可。
