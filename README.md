# Go-SWD 敏感词检测 API

基于 Gin 和 go-swd 的轻量级敏感词检测服务。

## 特性
- 支持 TOML 配置
- 自动生成随机 Bearer Token
- 自动加载本地 `custom_words.txt` 自定义词库
- 并发处理，高性能检测

## 快速开始
1. `go mod tidy`
2. `go run main.go`
3. 自动生成 `config.toml`，查看终端打印的 Token
4. 测试 API:
```bash
curl -X POST http://localhost:8080/api/v1/moderate \
  -H "Authorization: Bearer <你的Token>" \
  -H "Content-Type: application/json" \
  -d '[{"key":"test", "text":"输入违禁词"}]'
