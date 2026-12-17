# 测试目录说明

本目录存放跨服务的、按测试级别与服务作用域组织的测试代码与测试资产。策略与计数以
[docs/testing.md](../docs/testing.md) 为唯一事实来源。

## 目录层次

```text
test/
├── unit/                 # 单元测试：不依赖真实中间件，使用 mock / 内存实现
│   ├── auth/
│   ├── conversation/
│   ├── file/
│   ├── gateway/
│   ├── group/
│   ├── log/
│   ├── system/
│   └── user/
├── integration/          # 集成测试：依赖真实 MySQL / Redis / Kafka（运行在 WSL2 Ubuntu-26.04，端口经 localhost 转发）
│   ├── auth/
│   ├── conversation/
│   ├── file/
│   ├── gateway/
│   ├── group/
│   ├── log/
│   ├── system/
│   └── user/
├── e2e/                  # 端到端测试：按完整业务链路验证多个服务协作
│   ├── smoke/            # 冒烟：核心链路最小可用验证（登录、发消息等）
│   └── flows/            # 业务流：好友、单聊、群聊、文件、撤回/回复等完整流程
├── regression/           # 受保护回归测试：禁止未经批准修改或删除
├── fixtures/             # 测试夹具：SQL 初始化、JSON/YAML 样例数据、消息样本
└── helpers/              # 测试辅助：公共断言、测试客户端、容器/环境启动封装
```

## 约定

- 测试文件统一命名为 `*_test.go`。
- `integration/` 下测试文件顶部加 `//go:build integration`，`e2e/` 下加 `//go:build e2e`，`regression/` 下加 `//go:build regression`。
- `regression/` 下用例受 CI 保护：修改或删除须经指定批准人评审，删除测试函数或新增 `t.Skip` 会被 CI 拦截。
- 每个服务的作用域目录只放该服务相关的测试，跨服务流程放到 `e2e/flows/`。
- 新增或删除测试后运行 `python3 scripts/gen_testing.py`，同步更新 `docs/testing.md` 中的计数。
- 空目录通过 `.gitkeep` 保留在版本库中，新增测试后可删除对应 `.gitkeep`。