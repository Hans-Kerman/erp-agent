# erp-agent

一个用 Go 编写的最小 Agent Runtime 原型。

当前实现只关注核心控制流：

```text
Thinking → Executing → Thinking
              └──────→ Waiting → Executing / Thinking
```

Runtime 不内置业务审批和权限模型。Tool 可以返回 `AskUser`，由 Runtime 暂停当前 Run，接收回复后恢复模型或 Tool。

## 运行

```bash
go run ./cmd/demo
go test ./...
```

当前 Demo 使用脚本模型和内存 Tool，不连接真实模型、文件、ERP 或消息平台。

## 目录

- `core/`：最小 Agent Loop 和状态机
- `cmd/demo/`：可运行的控制流演示
- `AGENTS.md`、`REQUIREMENTS.md`：本地开发文档，不随仓库提交
