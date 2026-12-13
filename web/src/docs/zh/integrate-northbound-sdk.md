<!-- Copyright (C) 2026 YIQISOFT; SPDX-License-Identifier: Apache-2.0 -->

# 使用北向 Go SDK 接入应用

北向 Go SDK 让外部应用可以调用 NereidLink REST API 并订阅实时 WebSocket
通道，而无需接触 NATS 等内部传输。它位于平台仓库的
`sdk/northbound/go`，是一个独立 Go module，且绝不引用内部包。

## 选择凭证

| 凭证 | REST | WebSocket | 适用场景 |
|---|---|---|---|
| 服务账号（`client_credentials`） | 支持 | 支持 | 无人值守的机器集成，推荐选择 |
| 用户 API 密钥（`X-Api-Key`） | 支持 | GA 阶段不支持 | 以特定人类用户身份运行的脚本，参见[用户 API 密钥](help:page/integrate-api-keys) |

WebSocket 握手只接受 bearer token。持有 API 密钥但需要实时数据的应用
必须改用服务账号。

## 安装与版本

SDK 没有独立的发布标签。其版本跟随仓库：普通提交为 `0.0.0-dev`，
标签提交为去掉前缀 `v` 的仓库标签值，通过 `nlk.Version` 上报。请按提交
或仓库标签固定 module；Go 会把嵌套 module 解析为伪版本（pseudo-version）。

```bash
go get github.com/nereidai/nereidlink/sdk/northbound/go@<提交或仓库标签>
```

## REST 快速上手

```go
client, err := nlk.NewClient(baseURL,
    nlk.WithTenant(tenantID),
    nlk.WithCredentials(nlk.NewServiceAccountCredential(
        baseURL, clientID, clientSecret)),
)
if err != nil {
    return err
}

page, err := client.ListDevices(ctx, nlk.DeviceListFilter{Page: 1, PageSize: 50})
```

门面方法覆盖设备、profile、历史遥测、命令、告警、设备影子和属性；
`client.API()` 提供全量生成操作以覆盖其余接口。

约定：

- 每个非 2xx 响应都会解码为 `*nlk.APIError`；应基于稳定的 `Code`
  分支判断，不要依赖消息文本；提交支持工单时附上 `TraceID`；
- 列表接口返回分页信封；`nlk.Iterator[T]` 负责逐页遍历，空集合是非
  nil 的空切片；
- 写请求携带 `Idempotency-Key`；重试同一个逻辑操作时固定使用自己的键；
- 只有安全方法（GET/HEAD/OPTIONS）会自动重试，并采用有上限的抖动退避。

## 实时快速上手

GA 服务端只处理 `subscribe` 控制帧，因此每条连接的投递语义是
at-most-once：断线期间错过的帧不会回放。请通过 `OnConnect` 钩子在每次
（重新）连接后用 REST 做状态对账。

```go
rt, err := realtime.NewClient(baseURL, serviceAccountCreds,
    realtime.WithOnConnect(func(ctx context.Context) {
        // REST 补洞：快照在线状态、近期遥测和告警。
    }),
)
go func() { _ = rt.Run(ctx) }()

frames, err := rt.Subscribe("telemetry-main", realtime.Resource{
    Type: realtime.ResourceTelemetry, Tenant: tenantID,
    Devices: []string{deviceID},
})
for frame := range frames {
    var point realtime.TelemetryPoint
    if err := frame.Decode(&point); err != nil {
        continue
    }
    _ = point
}
```

一条连接多路复用全部 14 种可订阅资源。每个订阅都有有界 channel；默认的
慢消费者策略是丢弃最新帧并计入 `Dropped(id)`，同时提供 `Block` 和
`Disconnect` 策略。客户端会以有上限的指数退避自动重连，并在服务账号
令牌到期前主动重新拨号。

## 延伸阅读

完整的传输层规则——错误码词表、WebSocket 帧结构、配额与限流行为——见
仓库文档 `docs/protocols/northbound/integration-spec.md`，SDK 计划见
`docs/2026-12-12-northbound-sdk-plan.md`。凭证创建与范围参见
[用户 API 密钥](help:page/integrate-api-keys)。
