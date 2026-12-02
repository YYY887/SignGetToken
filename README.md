# SignGetToken

Go + Wails 后端监听真实的本机代理流量，匹配 `xhbcs.henau.edu.cn` 域名下所有路径、端口和请求方法。Vue 3 + Vite + Element Plus 界面提供抓包控制、Token 复制、SSL 证书管理和教程弹窗。显示和复制的内容为 Bearer 后面的 Token。

## 桌面程序

双击项目根目录的 `SignGetToken.exe` 即可运行，程序本身免安装。前端、`signflow-cat` 图标和 `success.mp3` 已嵌入可执行文件。运行使用 Windows 系统中的 WebView2 Runtime。

在 WSL 项目目录中也可以运行以下命令。

```bash
./SignGetToken.exe
```

1. 点击“教程”，复制提供的微信授权链接，发送给好友或文件传输助手。
2. 点击“开始抓包”。证书缺失时会提示并自动安装，出现系统证书提示时请同意。
3. 在这台电脑的微信中打开刚发送的链接，进入签到页面。
4. 获取成功后播放提示音，Token 自动显示，点击“复制”即可使用。

抓到 Token 后会恢复原代理，窗口保持打开。主界面底部默认显示 SSL 证书状态，点击后弹出证书管理窗口，支持手动安装、刷新和删除。证书默认保留，删除后再次开始抓包时会自动安装。

桌面端数据存储在 `%LOCALAPPDATA%\CheckinCapture`，CA 私钥使用 Windows 当前用户的 DPAPI 保护，Token 只保存在内存中。关闭窗口会先取消任务并等待代理恢复。

## 构建桌面端

构建需要 Go 1.25+、Node.js 22.12+ 和 Wails CLI v2.13.0。

```powershell
go install github.com/wailsapp/wails/v2/cmd/wails@v2.13.0
cd cmd/checkin-desktop/frontend
npm ci
npm run build
cd ..
wails build -platform windows/amd64 -o SignGetToken.exe
```

产物位于 `cmd/checkin-desktop/build/bin/SignGetToken.exe`。在 `cmd/checkin-desktop` 执行 `wails dev` 可以启动桌面开发模式。

## Windows 启动

命令行版本需要 Go 1.25 或更新版本。

```powershell
go run ./cmd/checkin-diagnostics
```

也可以运行已经构建的程序。

```powershell
.\checkin-diagnostics.exe
```

终端出现“真实抓包代理已就绪”后，在微信或浏览器里重新打开签到页面，让原应用发出请求。Windows 默认监听 `127.0.0.1:8899`，自动启用当前用户代理并信任本程序 CA。已有的普通 HTTP(S) 系统代理会继续作为上游使用。

命中请求后，标准输出只包含一行 Token，已去除 `Bearer` 前缀。运行状态写到标准错误。命令行版本在输出后退出，桌面窗口保持打开。加 `-json` 会输出包含 `authorization`、`token`、`method`、`url`、`statusCode` 和 `observedAt` 的 JSON。

## WSL 启动

要抓 Windows 微信或浏览器的请求，在 WSL 终端中运行 Windows 可执行文件。

```bash
./checkin-diagnostics.exe
```

如果需要自行在 WSL 构建 Windows 程序，运行以下命令。

```bash
GOOS=windows GOARCH=amd64 go build -o checkin-diagnostics.exe ./cmd/checkin-diagnostics
./checkin-diagnostics.exe
```

直接在 WSL 执行 `go run` 会启动 Linux 代理，默认采用手动配置模式。客户端需要指向该进程的代理端口，并信任启动时导出的 `.capture/ca.pem`。CA 和私钥保存在 `.capture/authority.json` 以供后续复用。Linux 进程无法直接管理 Windows 当前用户的系统代理和证书存储。

## 配置

命令行参数覆盖集中定义的默认值，运行 `-h` 可以查看完整列表。

| 参数 | 默认值 | 用途 |
| --- | --- | --- |
| `-target` | `https://xhbcs.henau.edu.cn` | 取 URL 的主机名，匹配该域名全部路径、端口和方法 |
| `-listen` | `127.0.0.1:8899` | 回环监听地址 |
| `-timeout` | `3m` | 等待请求的最长时间 |
| `-io-timeout` | `30s` | 网络连接、握手和单次转发超时 |
| `-upstream` | 沿用原系统代理 | 显式指定 HTTP(S) 代理 URL，或设为 `direct` |
| `-data-dir` | `.capture` | CA、私钥和恢复文件目录 |
| `-system-proxy` | Windows 为 true，其余为 false | 自动接管并恢复 Windows LAN 代理 |
| `-install-cert` | Windows 为 true，其余为 false | 自动安装并保留当前用户根证书 |
| `-remove-cert-on-exit` | false | 选择在命令行会话结束时移除 CA 信任 |
| `-json` | false | 输出结构化抓取结果 |
| `-recover` | false | 单独恢复异常退出时保留的状态 |

普通系统代理是可选依赖，上游连接或服务端证书校验失败会返回 502。如果这条请求已经带有目标鉴权信息，仍会输出已观察到的请求头，JSON 中会记录 502 状态。证书安装和系统代理设置在自动模式下是必需步骤，失败会回滚并退出。对于只有 PAC/自动发现的原配置，需要通过 `-upstream` 提供确定的转发方式，恢复时仍会保留原 PAC 和自动发现设置。

目标主机的 HTTPS 连接通过本程序 CA 解密，其它主机使用 CONNECT 隧道。HTTP 明文请求也按相同主机名筛选。请求可以携带查询参数。只提取单一有效 Bearer 值，缺少鉴权信息时继续等待下一条请求。上游 HTTPS 证书会正常校验。

## 停止和异常恢复

正常捕获、等待超时、Ctrl+C 和 SIGTERM 都会恢复代理。CA 有效期为一年，签发的域名证书有效期最长一天。CA 私钥在应用私有数据目录中持久保存，供下次抓包复用。根证书默认保留，界面中可手动删除，命令行也可用 `-remove-cert-on-exit` 选择退出时清理。

变更系统设置前，程序把原代理标志、服务器、绕过列表、PAC 地址以及本次 CA 公共证书同步保存到 `.capture/restore.json`。进程被强制结束或系统断电时，可以在原工作目录运行恢复命令，或重新启动抓包程序触发恢复。

```powershell
.\checkin-diagnostics.exe -recover
```

恢复失败时文件会保留，并返回明确错误。更改过 `-data-dir` 时，恢复命令也需要使用相同目录。运行期间请保留该目录。进程锁可防止同一目录同时启动多个抓包会话。

应用需要遵循系统代理并信任当前用户证书。如果原应用采用证书固定、独立代理配置或已经建立了直连连接，需要在应用内完成相应配置或重新连接后才会出现可解密流量。

## 接入 Wails

入口 `cmd/checkin-desktop/main_windows.go` 装配证书、代理、抓包服务与 Wails 窗口。`internal/application/desktop` 编排任务与证书状态，`internal/interfaces/desktop` 完成事件通知和剪贴板适配。窗口通过带版本号的状态快照接收结果，关闭时等待取消和清理完成。

## 验证

```powershell
npm --prefix cmd/checkin-desktop/frontend ci
npm --prefix cmd/checkin-desktop/frontend run build
gofmt -l (rg --files -g '*.go' -g '!**/node_modules/**')
go test ./...
go vet ./...
go build -o checkin-diagnostics.exe ./cmd/checkin-diagnostics
```

测试使用本地 HTTPS 服务，通过真实 CONNECT、TLS 和 HTTP 转发验证筛选、响应完整性、上游代理、取消和清理。Windows 平台测试只读查询系统代理。学校接口的实际捕获需要原应用产生已登录请求。
