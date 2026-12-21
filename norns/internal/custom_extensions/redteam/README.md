# Redteam 资产扩展

`norns redteam` 维护当前 Subject 工作目录下的资产台账，数据保存在
`.norns-redteam/assets.sqlite`。无需网络、额外配置或新的 Go 依赖。
扩展独立保存领域信息，不创建 Cognition，也不修改 `.norns/` 协议状态。

## 构建与接入

在 `norns/` 模块中执行：

```sh
go build -o ../bin/norns-redteam ./internal/custom_extensions/redteam/cmd/norns-redteam
```

将 `norns-redteam` 放在实际 `norns` 二进制同目录（Windows 为
`norns-redteam.exe`），即可执行 `norns redteam asset ...`。
通过发布脚本打包时显式选择扩展：

```sh
./release.sh norns --with-ext redteam
```

通过 `norns` 调用时使用其传入的 `NORNS_WORKSPACE`；直接运行扩展时，
未设置该变量则使用当前工作目录。查询和帮助不会初始化数据目录；
首次成功录入时创建台账。批量写操作使用 SQLite 事务，支持并行 Explorer
录入，操作全部成功后才提交。

台账属于工作目录，跨 Task 保留。`norns workspace reset` 不清理该扩展目录；
更换 Subject 时应使用新的工作目录，或由用户另行归档旧资产台账。

## 资产身份与粒度

格式为 `[protocol://]host:port[/path]`，必须显式提供 1–65535 的端口：

| 输入 | 保存的资产 URI | 类型 |
| --- | --- | --- |
| `EXAMPLE.com:080` | `example.com:80` | 协议未定的 Service |
| `example.com:8080/api` | `http://example.com:8080/api` | Web URI |
| `http://example.com:80` | `http://example.com:80/` | Web 根 URI |
| `https://example.com:443/api` | 原值 | Web URI |
| `ldap://dc.example:389` | 原值 | 非 Web Service |
| `[2001:db8::1]:8080/api` | `http://[2001:db8::1]:8080/api` | IPv6 Web URI |

省略协议时，带 path 才补 `http`；仅 `host:port` 不推断协议，也不参与
Web 覆盖率统计。HTTP/HTTPS 保留至 URI 层级，其他协议只支持 Service
层级，不能带 path。未定协议的 Service 与随后发现的显式 Web URI 是不同
条目，后者不会自动替换前者。

每条资产独立存储 `protocol` 和可空布尔值 `is_web`：

| 资产协议 | `protocol` | `is_web` |
| --- | --- | --- |
| HTTP | `"http"` | `true` |
| HTTPS | `"https"` | `true` |
| 已指定的非 Web 协议，如 LDAP | `"ldap"` | `false` |
| 只有 host:port、协议未定 | `""` | `null` |

JSON 始终输出这两个字段，`null` 不省略或替换为 `false`；数据库使用 SQL
NULL 保存不确定状态。分类依据录入的协议生成，不进行网络探测。仅
`is_web=true` 的资产可以标记覆盖并参与覆盖率统计，`false` 和 `null` 均不参与。
完整 URI 仍作为唯一键，HTTP 与 HTTPS 不会合并。

主机名不区分大小写，去除域名末尾的点；IPv6 地址及端口规范化。
域名使用 ASCII 或 Punycode。HTTP 与 HTTPS 是不同资产；路径区分大小写，
保留尾斜杠、重复斜杠和点路径段，避免改变服务端路由语义。
不接受内嵌凭据、Query、fragment 或反斜杠。API 参数、Header、请求方法与
Schema 等记录在 `info` 中，同一 URI 的不同请求方法不单独增加覆盖率分母。

## 录入

```sh
norns redteam asset add --uri 'http://api.example:8080/users' \
  --info 'GET 接口；要求 X-Client Header；参数 limit 为正整数'
norns redteam asset add --uri 'ldap://dc.example:389' --info '目录服务'
norns redteam asset add --file assets.csv
```

`--uri` 和 `--file` 必须且只能指定一个；`--info` 仅能与 `--uri` 配合。
重复 URI 不创建新资产，新 info 作为独立片段按录入顺序追加，完全相同的
片段去重，未提供 info 不清除旧值。追加信息不清除已有覆盖标记。

CSV 使用 UTF-8，支持 BOM、标准 CSV 引号与 info 内的逗号、换行。
表头必须包含 `uri`，可以额外包含 `info`，不接受重复或未知列。例如：

```csv
uri,info
http://api.example:8080/users,"GET；参数 limit，Header: X-Client"
ldap://dc.example:389,目录服务
```

整批先校验后写入；任一行无效时全部不生效。重复 URI 行的不同 info 均会
追加；重复片段只保存一次。

## 查看

```sh
norns redteam asset list
norns redteam asset list --host api.example
norns redteam asset list --service api.example:8080
norns redteam asset list --uri 'http://api.example:8080/users'
```

三个筛选参数互斥。默认输出 Host → Service → URI 的嵌套 JSON；
每个 Service 分组输出独立的 `protocol` 和 `is_web`，同一 host:port 的不同
协议分别列出，协议未定的 Service 也单独显示为 `protocol=""`、`is_web=null`。
非 Web 及协议未定的资产只显示到 Service 层级；Web URI 列表同时输出
完整 URI、`protocol`、`is_web=true` 和覆盖标记。
列表包含 Web URI 的覆盖标记，但不显示 info。
仅 `--uri` 单条详情显示累计 info、覆盖标记及录入/更新时间；该参数也支持
精确查看非 Web Service 的 URI。单条不存在返回 `ASSET_NOT_FOUND`；
Host/Service 无匹配项返回空列表。排序稳定，与录入顺序无关。

## 标记覆盖与覆盖率

```sh
norns redteam asset cover --uri 'http://api.example:8080/users'
norns redteam asset cover --file covered.csv
norns redteam asset coverage-rate
norns redteam asset coverage-rate --full
```

cover 仅接受已录入且 `is_web=true` 的 HTTP/HTTPS URI。CSV 必须包含 `uri` 列，也可复用
录入 CSV 的 `info` 列，但 cover 不会修改 info。批量中任何资产未录入或
不是 Web URI 时整批回滚；重复覆盖不产生额外计数。

覆盖仅表示对该资产已经进行信息收集或漏洞尝试，不表示无漏洞、已穷尽或
没有进一步利用空间。命令只记录标记，不替代实际测试，也不访问目标。

覆盖率为 `已覆盖且 is_web=true 的资产数量 / is_web=true 的资产数量 × 100`，
非 Web（false）和协议未定（null）的 Service 均不计入分子或分母。
空台账返回 0%，`meets_minimum=false`；
恰好 70% 达标，比较使用实际数量，不以四舍五入后的百分比判断。
新增未覆盖 Web URI 后，覆盖率与达标状态可能下降。

```json
{
  "total": 10,
  "covered": 7,
  "uncovered": 3,
  "coverage_rate": 70,
  "minimum_required": 70,
  "meets_minimum": true
}
```

`--full` 额外返回 `covered_assets` 和 `uncovered_assets` URI 数组，空列表为
`[]`。成功使用 Norns 的 `ok/data/warnings/message` JSON 封装输出到 stdout；
失败使用 `ok=false/error` 输出到 stderr。参数错误退出码为 2，其他错误为 1。

## Redteam 领域使用约定

- 在渗透测试、红队攻防和 AD／多阶段渗透类 CTF 中，创建 `meta.type=asset`
  的认知前，必须先录入对应已知资产；其他类型任务不要求 asset 操作。
- 上述任务中，只有**未限定漏洞测试范围的 Web 渗透任务**要求对已完成信息
  收集或漏洞尝试的 URI 标记覆盖，并在任务完结前保证覆盖率至少 70%。
  其他任务不要求覆盖标记，也不受覆盖率限制。
- 达到 70% 只满足一项完结前提，不能替代 Task Purpose、证据和其他约束。
  资产录入情况不是认知已经验证的证明，发现仍须通过 Norns 创建 Cognition。
- 扩展不自动判断任务类型、不拦截核心 `cognition add` 或 `task close`；
  录入顺序与适用任务的完结约束由领域角色遵守。此实现未改写领域角色文件。

## 验证

在 `norns/` 模块中运行：

```sh
go test ./internal/custom_extensions/redteam/...
```
