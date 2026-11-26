# 服务器状态

路径前缀 `/api/v1/server`，代码见 `server/controller/server.go`，采集逻辑见 `core/func/os/serverMetrics.go`（基于 gopsutil），前端调用见 `web/src/api/server.ts`，类型见 `web/src/types/server.ts`。前端页面每 10 秒刷新一次。更完整的监控见 [服务器监控](./monitor.md)。

### GET /api/v1/server/state

- 简介：获取服务器状态
- 权限：登录 + API 授权

实时采集服务进程所在主机的运行时、CPU、内存和磁盘信息。CPU 使用率需采样 200 毫秒，接口耗时至少为 200 毫秒。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/server/state
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
{
  "os": {"goos": "linux", "numCpu": 8, "compiler": "gc", "goVersion": "go1.24.0", "numGoroutine": 42},
  "cpu": {"cpus": [12.5, 3.1, 8.0, 0.0, 5.2, 1.0, 2.4, 6.7], "cores": 4},
  "ram": {"usedMb": 6144, "totalMb": 16384, "usedPercent": 37},
  "disk": {"mountPoint": "/", "usedMb": 102400, "usedGb": 100, "totalMb": 512000, "totalGb": 500, "usedPercent": 20}
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| os.goos | string | 操作系统（Go 的 `runtime.GOOS`） |
| os.numCpu | integer | 逻辑 CPU 数 |
| os.compiler | string | Go 编译器 |
| os.goVersion | string | Go 版本 |
| os.numGoroutine | integer | 当前 goroutine 数 |
| cpu.cpus | number[] | 每个逻辑核的使用率，0–100 |
| cpu.cores | integer | 物理核数 |
| ram.usedMb | integer | 已用内存（MiB，向下取整） |
| ram.totalMb | integer | 总内存（MiB，向下取整） |
| ram.usedPercent | integer | 内存使用率，0–100，向下取整 |
| disk.mountPoint | string | 统计的路径：服务运行目录所在的盘符根目录（Windows 如 `C:\`），其他系统固定为 `/` |
| disk.usedMb | integer | 已用空间（MiB，向下取整） |
| disk.usedGb | integer | 已用空间（GiB，向下取整） |
| disk.totalMb | integer | 总空间（MiB，向下取整） |
| disk.totalGb | integer | 总空间（GiB，向下取整） |
| disk.usedPercent | integer | 磁盘使用率，0–100，向下取整 |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 500 | 采集错误的具体原因 | HTTP 500；读取 CPU、内存或磁盘信息失败 |
