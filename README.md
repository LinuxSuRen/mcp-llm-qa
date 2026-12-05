<p align="center"><img src="docs/logo.svg" width="112" alt="MCP LLM QA logo"></p>

# MCP LLM QA

[![CI](https://github.com/LinuxSuRen/mcp-llm-qa/actions/workflows/ci.yml/badge.svg)](https://github.com/LinuxSuRen/mcp-llm-qa/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/LinuxSuRen/mcp-llm-qa)](https://github.com/LinuxSuRen/mcp-llm-qa/releases)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

一个轻量的 MCP 问答服务：在 Web 界面配置兼容 OpenAI Chat Completions 的模型地址、模型名和 API Key，让语音助手或其他 MCP 客户端使用大模型回答开放性问题。

- **MCP Streamable HTTP**：`ask_llm` 接收问题并返回纯文本回答，支持独立 Bearer Token。
- **配置界面**：保存模型地址、模型名、API Key 和可选系统提示词；内置问答测试。
- **适合树莓派**：单二进制，支持 Linux ARMv7、ARM64 和 AMD64；不需要在设备上运行模型。
- **音频客户端**：兼容 [audio-wake](https://github.com/LinuxSuRen/audio-wake) 的 MCP 服务器配置。

> 问题和系统提示词会发送给配置的模型服务，可能产生费用。请只使用可信的服务，不要发送不希望共享的信息。

## 快速开始

从 [Releases](https://github.com/LinuxSuRen/mcp-llm-qa/releases) 下载适合系统的压缩包并解压，运行：

```bash
./mcp-llm-qa
```

或从源码安装（需要 Go 1.25 及以上）：

```bash
go install github.com/LinuxSuRen/mcp-llm-qa@latest
mcp-llm-qa
```

也可使用容器镜像：

```bash
mkdir -p data && chmod 700 data
docker run --rm --user "$(id -u):$(id -g)" -p 127.0.0.1:18100:18100 \
  -v "$PWD/data:/data" ghcr.io/linuxsuren/mcp-llm-qa:latest
```

打开 <http://127.0.0.1:18100>。首次启动自动生成两个独立的随机令牌，权限均为 `0600`：

```bash
# 默认数据目录；容器使用挂载的 ./data
cat ~/.local/share/mcp-llm-qa/admin-token
cat ~/.local/share/mcp-llm-qa/mcp-token
```

用 `admin-token` 登录界面，填写模型基础地址（包含 `/v1` 等服务要求的路径）、模型名称、可选 API Key 和系统提示词，点击「保存设置」，然后用「试试问答」验证。留空 API Key 会保留已保存的密钥；勾选删除可清除密钥。服务不会在设置响应或日志中返回密钥。

配置保存在数据目录的 `settings.json`，权限为 `0600`；API Key **未加密存储**，请保护该目录。设置立即生效；每次问答独立，不保存聊天记录。可用 `mcp-llm-qa version` 查看版本。

## MCP 客户端

端点为 `http://127.0.0.1:18100/mcp`，工具 `ask_llm` 接收 `{"question":"你的问题"}`，返回 `text` 内容。该工具标记为只读，不操作设备，但会请求模型服务并可能产生费用。

在 audio-wake 的「MCP 服务器（JSON）」中配置：

```json
{
  "mcpServers": {
    "llm-qa": {
      "type": "http",
      "url": "http://127.0.0.1:18100/mcp",
      "headers": {
        "Authorization": "Bearer <mcp-token>"
      }
    }
  }
}
```

将 `<mcp-token>` 替换为本机令牌，刷新工具列表。audio-wake 的大模型意图解析也需按照其文档单独启用并配置；由它决定何时调用 `llm-qa__ask_llm`。若客户端与服务不在同一主机，应使用受保护的隧道或 HTTPS 反向代理。

## 树莓派部署

下载 Linux ARMv7 或 ARM64 发行包，安装到 `~/.local/bin/mcp-llm-qa`。仓库提供 [用户级 systemd 服务](deploy/mcp-llm-qa.service)，无需 root：

```bash
mkdir -p ~/.local/bin ~/.local/share/mcp-llm-qa ~/.config/systemd/user
chmod 700 ~/.local/share/mcp-llm-qa
install -m 755 mcp-llm-qa ~/.local/bin/mcp-llm-qa
install -m 644 deploy/mcp-llm-qa.service ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable --now mcp-llm-qa
systemctl --user status mcp-llm-qa --no-pager
```

如需用户登出后继续运行，可由管理员为该用户启用 systemd linger。默认只监听树莓派的本机接口；在自己的电脑上打开界面：

```bash
ssh -L 18100:127.0.0.1:18100 pi@raspberrypi.local
```

然后访问 <http://127.0.0.1:18100>。管理令牌和 MCP 令牌分别位于树莓派数据目录中。不要把令牌和 API Key 写入源码或提交到仓库。

## 安全与运行选项

默认监听 `127.0.0.1:18100`。`--listen` 可调整地址，`--data-dir` 可调整数据目录；数据目录必须仅对当前用户开放（如 `0700`）。如果暴露到其他设备，应使用 HTTPS 反向代理或 VPN，并限制网络访问。HTTP 会明文传输令牌、问题和密钥，不应暴露到公网。管理令牌可修改模型配置，MCP 令牌可发起模型请求，两者都应视为密码。令牌遗失或泄露时停止服务，删除相应令牌文件并重启，重新配置客户端。

模型请求超时为 25 秒，以适配 audio-wake 的工具调用超时；大问题不超过 12000 字节。模型不可用时返回工具错误，不伪造答案。

## 开发

```bash
make build
make test
```

Web 构建产物提交在 `web/dist`，使 `go install` 的二进制也包含界面。修改界面后请运行 `npm --prefix web ci && npm --prefix web run build` 并提交更新后的产物。CI 检查构建产物、Go 格式、测试与静态分析；`v*` 标签触发多平台二进制、校验和及多架构 GHCR 镜像发布。

## 许可

[Apache License 2.0](LICENSE)。
