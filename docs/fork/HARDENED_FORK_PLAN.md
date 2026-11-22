# s-ui 安全加固 Fork：运行权限评估与演进计划

> **日期**：2026-10-29（同日修订：确定公开发布、默认 capability、不做 Docker；补充版本差异与迁移风险；开始实施）
> **基线**：评估基于上游 `main` @ `9f5d7f6`（v1.6.6 之后，含 #1298「面板内一键升级」）。**Fork 分支 `hardened` 从 tag `v1.6.6` 拉出**（只跟上游 release tag），所以 #1298 还不在分支里，P1/P1b 等上游发版后再打。
> **状态**：P2、P3、P4、P6、P7、P8 已在 `hardened` 分支实现，进度见 [PATCHES.md](PATCHES.md)。第 4、5 节的 `sui-update`、`fork-release.yml`、`fork-ci.yml`、`fork-upstream-sync.yml` 已于 2026-10-29 实现，实现与设计的差异见 5.5。首个版本 `v1.6.6.1` 已于 2026-10-30 发布并独立验证（见 PATCHES.md）。本文件位于 Fork 专属目录 `docs/fork/`，上游没有这个目录，同步时不会冲突。
> **公开约定**：本仓库计划公开。具体节点清单、IP、域名、端口和拓扑**不进本仓库**，统一放在私有运维仓库。

---

## 0. 结论速览

1. **可以先不等 Fork，先推 Drop-in**：官方升级不会覆盖 Systemd Drop-in（`install.sh:585` 只 `cp -f` 主 unit，不碰 `s-ui.service.d/`）。首台实验节点跑的是 1.5.1，其他版本要按节点验证，并且要补上第 2 节的缺口，其中 G2、G3 会导致服务故障。
2. **降权后有 3 个功能问题首台实验节点没有覆盖到**：备份下载失败；启用 `cache_file` 时 sing-box 核心起不来；root 跑 CLI 后数据库属主变成 root。
3. **默认 capability 定为只有 `CAP_NET_BIND_SERVICE`**。用到 TUN、tproxy、`routing_mark` 的节点再单独追加 `CAP_NET_ADMIN`，见 3.2。
4. **升级机制**：面板只保留「新版本提醒」并指向 Fork 仓库。真正的升级交给 root 侧的 `sui-update`：校验签名、自动回滚，由运维控制机按金丝雀顺序下发。
5. **Fork 尽量少改上游代码**：Go 层改 6 处（P1、P1b、P2、P3、P6、P7），每处只有几行。其余改动全部放在新增文件里。上游的 `release.yml`、`docker.yml` 停用但不删除。
6. **版本号用四段式 `上游版本.N`**（如 `1.6.6.1`），**前提是打 P6 补丁**：迁移代码的 `parseVersion` 只认三段，会把 `1.6.6.1` 读成 `1.6.0`（见 7.2）。
7. **老版本节点直接升级有删表风险（官方版本）**：从 1.2 以前装起来的节点可能还留着 `bin/config.json`。如果数据库的 `version` 行又缺失，官方的 `sui migrate` 会**删掉入站、出站、端点三张表，再用这个旧文件重建**（见 7.1）。Fork 用 P7 在迁移代码里修掉；在官方版本上升级前仍要先盘点。
8. **公开发布，不做 Docker**：直接用公开的 GitHub Releases，不需要 R2 镜像。自用节点都是脚本安装，Docker 方案只作为给上游的 PR 草案（3.4）。

---

## 1. 现状校准（更正 Gemini prompt 的前提）

| prompt 中的前提 | 实际情况（基于本地仓库代码） |
| :--- | :--- |
| 官方 unit 完全没有加固 | v1.6.1（`f344f64`，2026-09-12）起已经有 `NoNewPrivileges`、`PrivateTmp`、`ProtectHome=read-only`。**但仍以 root 运行、持有全部能力，也没有 `ProtectSystem`**，所以「全 root 高危」的判断仍然成立。 |
| 证书硬编码依赖 `/root/.acme` | Go 代码里**没有任何 `/root` 硬编码**，证书路径来自数据库设置（`webCertFile` 等）。`/root` 依赖都在 `s-ui.sh` 的 acme 流程里：`s-ui.sh:617` 写死 `/root/cert/<domain>`，`:645-647` 用 `--installcert` 装到这里；Cloudflare 证书在 `:678`，写死 `/root/cert-CF`。部署侧常见的 `/root/.acme*` 路径是 acme.sh 的默认安装位置。 |
| 面板 HTTPS 换证书要重启 | 面板和订阅的 TLS **已经支持热加载**：`network/tls.go:47-66` 每次握手都检查文件 mtime，变化后重新加载。 |
| Docker 用 su-exec 降权会丢 capabilities | 判断正确。见 3.4（只作为上游 PR 草案）。 |
| 面板一键升级 = 覆盖二进制 + systemd-run 重启 | 判断正确，但这是 **#1298 刚合入 main、还没发版**的功能。`service/upgrade.go:130-197, 342-359`：只校验同源的 SHA256SUMS（**没有签名**），用 `os.Rename` 覆盖二进制，同时覆盖 `/usr/bin/s-ui` 和主 unit，再通过 `systemd-run` 以 root 执行 `sui migrate` 并重启。 |

---

## 2. 降权后的已知缺口

| # | 缺口 | 位置 | 后果 | 处置 |
| :--- | :--- | :--- | :--- | :--- |
| G1 | 备份导出的临时文件建在**二进制目录**里 | `database/backup.go:36-39`（面板「下载备份」和 `sui backup` CLI 共用） | `ProtectSystem=strict` 下该目录只读，**备份下载失败** | 临时改用停服冷拷贝 `db/`；Fork 中修复（P2） |
| G2 | sing-box 的相对路径以 CWD=`/usr/local/s-ui` 为基准 | `core/box.go:421`（`cache_file` 默认写 `cache.db`）、`core/log.go:118`（`log.output`）、本地 rule-set | 启用 `cache_file` 时**核心启动失败**；相对路径的日志或规则集写入失败 | 设置 `WorkingDirectory=/usr/local/s-ui/db`。用相对路径引用的本地 rule-set 文件要先迁过去 |
| G3 | root 执行 CLI 后，DB 和 `-wal`/`-shm` 属主变成 root | `install.sh:386,409,429,448,602`；`s-ui.sh:164-218` | 服务报 `attempt to write a readonly database` | 加 `ExecStartPre=+/bin/chown -hR s-ui:s-ui /usr/local/s-ui/db` 兜底；Fork 中 CLI 改用 `runuser`（3.3） |
| G4 | 面板「升级」按钮依旧显示，并且写死 `alireza0` | `service/upgrade.go:59-62,148`；`service/update.go:17` | 降权后点击会失败（失败是安全的），但会误导运维。Fork 如果不改，它会引导用户装回官方版 | 运维约定不要使用；Fork 中修复（P1、P1b） |
| G5 | `s-ui.sh` 卸载时执行 `rm -rf /etc/s-ui/` | `s-ui.sh:148` | 把 `/etc/s-ui/cert` 一起删掉 | 运维知会；Fork 卸载时保留证书目录 |
| G6 | 自签证书写到 `/etc/sing-box/self.*`，权限 root 0600 | `s-ui.sh:826-874` | 降权后读不到 | Fork 改为写 `/etc/s-ui/cert/self/`，`root:s-ui 0640` |
| G7 | 给了用不上的 `CAP_NET_ADMIN`、`CAP_NET_RAW` | 早期降权实验 | 主机上如果还跑着依赖 nftables、路由表或 XDP 的其他网络组件，被攻破的面板进程可以改写或拆掉它们 | 按节点授予能力（3.2） |
| G8 | 多个 drop-in 之间，`CapabilityBoundingSet`、`AmbientCapabilities`、`ReadWritePaths` 是**累加合并**的 | systemd 语义 | 在后加载的文件里想收窄，实际不会生效 | 先写一行空赋值重置（例如 `CapabilityBoundingSet=` 会把集合清空），再写新值 |

---

## 3. 代码层面的原生改造方案

### 3.1 原则与补丁清单

- **最小 diff**：上游文件只做必要修改，Fork 自己的逻辑都放进新文件。
- **能上游化的先提 PR**：上游最近在主动做加固，通用修复被合并的概率高。每被合并一个，Fork 就少维护一份。
- **补丁台账**：`docs/fork/PATCHES.md`，每个补丁记录改了哪个上游文件、原因、是否已提交上游、PR 链接。

| 补丁 | 文件 | 内容 | 能否上游化 |
| :--- | :--- | :--- | :--- |
| P1 | `service/upgrade.go` | `updateMethod()` 在 `os.Geteuid() != 0` 时返回 `UpdateManual` | ✅ |
| P1b | `service/update.go`、`service/upgrade.go` | 把 `latestReleaseURL`、`releaseDownloadURL` 改成由 `var releaseRepo = "alireza0/s-ui"` 拼接，Fork 构建时用 `-ldflags -X github.com/alireza0/s-ui/service.releaseRepo=<owner>/s-ui` 覆盖 | ✅ |
| P2 | `database/backup.go:36-39`、`database/db.go` | 临时文件改建在当前打开的数据库所在目录（`OpenDB` 记下的目录） | ✅ |
| P3 | `service/setting.go` | 保存 `webCertFile` 等设置时，用当前进程身份试一次 `tls.LoadX509KeyPair`，防止填了进程读不到的路径、下次重启后面板起不来 | ✅ |
| P6 | `cmd/migration/main.go:166-182` | `parseVersion` 只取前三段，忽略之后的部分；配套补测试（见 7.2） | ✅（低优先，上游用不上） |
| P7 | `cmd/migration/main.go` | version 行缺失、但 inbounds/outbounds/endpoints 已有数据时，跳过 1.1/1.2 遗留迁移，不再删表重建（见 7.1） | ✅（纯 bugfix） |
| P4 | `s-ui.service`、`install.sh`、`s-ui.sh` | 见 3.2、3.3 | 部分 |
| P5 | `Dockerfile`、`entrypoint.sh` | 见 3.4，**Fork 不发布镜像**，只作为上游 PR | ✅ |

### 3.2 Systemd unit 与能力档案

**默认 capability 的选择**：Capabilities 是把 root 权限拆成的几十个小块。

- `CAP_NET_BIND_SERVICE`：只允许监听 1024 以下的端口（例如 443）。
- `CAP_NET_ADMIN`：可以改防火墙、路由、网卡，也就是这台主机上其他网络组件赖以运行的那些东西。
- `CAP_NET_RAW`：可以收发原始包、伪造报文。

只跑 VMess/VLESS 这类普通入站，只需要前一项；端口都在 1024 以上时，一项都不需要。所以**默认只给 `CAP_NET_BIND_SERVICE`**，其他能力按需追加。由于 G8 的累加语义，「默认最小、按需加」比「默认给全、按需减」更不容易出错。

主 unit（Fork 版 `s-ui.service`）：

```ini
[Unit]
Description=s-ui Service (hardened fork)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=s-ui
Group=s-ui
Environment=SUI_DB_FOLDER=/usr/local/s-ui/db
# G2：sing-box 的相对路径（cache.db、log.output、本地 rule-set）落到可写目录
WorkingDirectory=/usr/local/s-ui/db
# G3 兜底："+" 表示以 root 身份执行，且不受沙箱限制
ExecStartPre=+/bin/chown -hR s-ui:s-ui /usr/local/s-ui/db
ExecStart=/usr/local/s-ui/sui
Restart=on-failure
RestartSec=10s
LimitNOFILE=1048576
UMask=0077

CapabilityBoundingSet=CAP_NET_BIND_SERVICE
AmbientCapabilities=CAP_NET_BIND_SERVICE
NoNewPrivileges=true

# Tier 1：已在实机验证
ProtectSystem=strict
ReadWritePaths=/usr/local/s-ui/db
ProtectHome=true
PrivateTmp=true
ProtectKernelTunables=true
ProtectControlGroups=true

# Tier 2：金丝雀验证后转为默认（可用 systemd-analyze security s-ui 打分）
ProtectKernelModules=true
ProtectKernelLogs=true
ProtectClock=true
ProtectHostname=true
RestrictSUIDSGID=true
RestrictRealtime=true
RestrictNamespaces=true
LockPersonality=true
SystemCallArchitectures=native
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK

[Install]
WantedBy=multi-user.target
```

**能力档案**（放在 `packaging/hardened/profiles/`，部署为 `/etc/systemd/system/s-ui.service.d/20-cap-*.conf`）：

| 节点用到的功能 | 需要的能力或设置 | 备注 |
| :--- | :--- | :--- |
| 面板、订阅、入站端口全都 ≥1024 | 不需要任何能力：写 `CapabilityBoundingSet=` 和 `AmbientCapabilities=` 两行空赋值清零 | 权限最小 |
| 有端口 <1024（如 443） | 基线已经包含 | — |
| TUN 入站（auto_route / auto_redirect） | `CAP_NET_ADMIN`；如果开了 `PrivateDevices`，还要加 `DeviceAllow=/dev/net/tun rw`；可能需要 `ProtectKernelTunables=false` | ⚠️ 需要单独金丝雀验证 |
| tproxy 入站、`routing_mark` / `default_mark` | `CAP_NET_ADMIN` | 用于 IP_TRANSPARENT 和 SO_MARK |
| `bind_interface` | 内核 ≥5.7 不需要 | — |
| `ntp.write_to_system`、`network_namespaces` | 分别需要 `SYS_TIME`、`SYS_ADMIN` | **加固版不支持**，时间同步交给 chrony |

### 3.3 `install.sh` / `s-ui.sh`

1. **用户与目录**（幂等）：
   - 创建用户：`useradd --system --no-create-home --shell /usr/sbin/nologin s-ui`。
   - `/usr/local/s-ui` 和 `sui`：`root:root 0755`。**二进制不能让 s-ui 用户写**，否则进程被攻破后可以替换自身实现持久化。
   - `db/`：`s-ui:s-ui 0700`。
   - `/etc/s-ui/cert`：`root:s-ui 0750`。
2. **所有 CLI 调用改用统一封装**，替换 `install.sh:386,409,429,435,448,602` 和 `s-ui.sh:164,173,178,185,207,212,218`：

   ```bash
   SUI_USER=s-ui
   sui_cli() {
       if id -u "$SUI_USER" >/dev/null 2>&1; then
           runuser -u "$SUI_USER" -- /usr/local/s-ui/sui "$@"
       else
           /usr/local/s-ui/sui "$@"
       fi
   }
   ```

3. 主 unit 随版本覆盖，节点之间的差异全部放在 `s-ui.service.d/`。
4. 卸载时保留 `/etc/s-ui/cert`（G5）；自签证书改写 `/etc/s-ui/cert/self/`（G6）。
5. 删掉菜单里的「在线更新」和「从 alireza0 重装」，改为调用 `sui-update`（第 4 节）。
6. `/usr/local/s-ui/bin` 的处理**保持上游原样**（只打印警告）。不能简单地把 `bin/config.json` 移走：真正从 1.1 升级的库要靠它迁移。删表问题由 P7 在 Go 里按「表里是否已有数据」判断（7.1）。

### 3.4 Docker（不在 Fork 范围内，只作为上游 PR 草案，未实测）

Docker 给非 root 用户只设置 bounding set，permitted 和 effective 都是空的，也不支持 ambient（moby PR #36587）。`setcap` 文件能力又和 `no-new-privileges` 冲突（moby #45491）。所以 entrypoint 应该以 root 启动，只把数据卷交给目标用户，然后用 `setpriv` 带 ambient caps 切换身份：

```sh
CAPS=",+net_bind_service"   # 必须是 compose 中 cap_add 的子集
chown -hR "$SUI_UID:$SUI_GID" "$DB_FOLDER"        # 不像现在这样 chown 二进制
cd "$DB_FOLDER"
exec setpriv --reuid="$SUI_UID" --regid="$SUI_GID" --clear-groups \
	--inh-caps="-all$CAPS" --ambient-caps="-all$CAPS" \
	--bounding-set="-all$CAPS" -- /app/sui
```

对应的 compose 配置：`cap_drop: [ALL]`，`cap_add` 里放 `CHOWN, DAC_OVERRIDE, SETUID, SETGID, SETPCAP, NET_BIND_SERVICE`。前 5 项只给 entrypoint 的 root 阶段用，会被 `--bounding-set` 从 sui 进程上剥掉。镜像里还要装 `setpriv`，并且把 `libcronet.so` 从 `releases/latest` 改成固定版本加校验和。

### 3.5 证书：抽象放在部署约定里，不放进 Go

Go 层已经满足要求：路径完全由配置决定，而且支持热加载。所以只需要做以下几件事：

1. **约定目录**：`/etc/s-ui/cert/<name>/fullchain.pem` 和 `privkey.pem`，目录 `root:s-ui 0750`，文件 `root:s-ui 0640`。文件名里不要带 `*`（泛域名证书很容易产生这种名字），否则在 shell 里会被当成通配符展开。
2. **acme.sh 仍以 root 运行**，安装证书时写入约定目录：

   ```bash
   ~/.acme.sh/acme.sh --install-cert -d "$domain" \
       --key-file       "/etc/s-ui/cert/$domain/privkey.pem" \
       --fullchain-file "/etc/s-ui/cert/$domain/fullchain.pem" \
       --reloadcmd "chgrp s-ui /etc/s-ui/cert/$domain/*.pem && chmod 640 /etc/s-ui/cert/$domain/*.pem"
   ```

   面板和订阅会按 mtime 自动重载证书。sing-box 入站的 TLS 证书会不会热加载**需要实测**，保守的做法是续期后执行一次 `systemctl restart s-ui`。
3. 其他证书分发脚本也直接写约定目录，用 `install -m 640 -g s-ui` 写临时文件再 `mv`，保证替换是原子的。
4. P3：保存证书路径时先校验可读，避免把面板锁死。
5. systemd 的 `LoadCredential=` 只在启动时快照一次证书，续期后必须重启，面板的热加载也就用不上了。**不作为首选。**

---

## 4. 升级机制：剥离执行权，改为外部受控升级

| 方案 | 结论 |
| :--- | :--- |
| A. 彻底删除升级功能 | ✗ 每次同步上游都要处理冲突，而且连新版本提醒也没了 |
| **B. 面板只提醒，执行交给 root 侧的 `sui-update`，由控制机下发** | **✓ 采用**。Go 改动极小（P1、P1b）；签名校验集中在一个地方；多节点按金丝雀顺序推进比逐台点按钮更安全 |
| C. 面板写请求文件，由 root 的 `.path` unit 触发 `sui-update` | 等 B 稳定后再看。它需要 Fork 前端仓库，会带来额外的维护负担 |

**`sui-update` 流程**（实现：`packaging/hardened/sui-update`，随 release 分发，装到 `/usr/local/sbin/sui-update`，`root 0755`）：

```text
sui-update [--version v1.6.6.1] [--binary-only] [--dry-run] [--force]
           [--from-dir DIR] [--health-wait 60]
 1. 只支持 systemd。读取可选的 /etc/s-ui/update.conf（必须 root 所有、他人不可写；可覆盖
    SUI_REPO、SIGNERS、BACKUP_ROOT、KEEP_BACKUPS）和 /etc/s-ui/release-signers。
    flock 防止并发
 2. 下载 SHA256SUMS、SHA256SUMS.sig 和本机架构的 tarball（--from-dir 时从本地目录取，
    给控制机推送和离线环境用，校验照做），校验签名：
      ssh-keygen -Y verify -f /etc/s-ui/release-signers -I s-ui-hardened-release                  -n s-ui-release -s SHA256SUMS.sig < SHA256SUMS
 3. tarball 的 sha256 必须和已签名清单一致
 4. 解包到 mktemp 私有目录；执行新的 sui -v，版本号必须等于 --version
    （同版本 + --binary-only 时什么也不做，除非 --force；--dry-run 到这里结束）
 5. systemctl stop s-ui；把整个 db/、旧 sui、/usr/bin/s-ui、主 unit 冷备份到
    /var/backups/s-ui/<ts>/（0700，保留最近 5 份）
 6. 旧二进制另存为 sui.prev；用「写临时文件再 mv」的方式装上新的 sui、s-ui.sh、sui-update
    和 profiles/（参考副本）。没有 --binary-only 时，再建 s-ui 用户、装主 unit、
    建 /etc/s-ui/cert；节点上已有的 drop-in 不碰
 7. daemon-reload，按 unit 的 User= 确定运行身份：非 root 时先把 db/ chown 给它，
    再以这个身份（runuser）执行 sui migrate
 8. 如果升级前服务在运行：启动，然后观察 --health-wait 秒：全程 is-active、NRestarts 不增加，
    并且 sui healthcheck 至少成功一次。升级前服务是停着的，就保持停止、不做检查
 9. 第 6 步之后任何一步失败（含 migrate 失败、健康检查失败）都自动回滚：恢复旧二进制、
    s-ui.sh、unit 和整个 db/（迁移只能向前），按原状态启动，返回非 0
```

签名数据只有 `SHA256SUMS` 一个文件，tarball 由它间接覆盖。`release-signers` 是信任锚：`install.sh` 首次安装时写入，之后 `install.sh` 和 `sui-update` 都不会覆盖它，换签名钥匙必须手工下发。签名用 OpenSSH 自带的 `ssh-keygen -Y`（需要 OpenSSH ≥8.1），节点上不用另装任何东西。

H1 拦截（原设计的第 5 步）没有实现：`sui-update` 只安装 Fork 自己签名的版本，而 Fork 带 P7。官方版本上的 H1 风险靠盘点处理（7.1）。

`--binary-only` 用来把「升级版本」和「切换到加固 unit」拆成两次独立变更（6.3）。

---

## 5. 上游同步与 CI/CD

### 5.1 仓库与分支模型

- `upstream` = `alireza0/s-ui`；`origin` = **公开**的 `<owner>/s-ui`。
- `main` 就是加固主线，只合并上游的 **release tag**（不跟上游 `main`）。开启 `git rerere`。
- tag 命名：`v<上游版本>.<N>`。三段的 tag 属于上游，四段的属于我们（依赖 P6）。
- 前端 submodule 不 Fork，指针随上游合并一起更新。
- 发布渠道：公开的 GitHub Releases。节点检查和下载 release 都不需要 token（私有仓库的 API 没有认证会直接返回 404）。

### 5.2 Workflow

上游的 `release.yml`、`docker.yml` 用 `gh workflow disable` 停用，但不删除文件，否则每次同步都会出现 modify/delete 冲突。`test.yml` 带 `workflow_call`，可以直接复用。

**`fork-upstream-sync.yml`**（每天运行一次）：

- 用 GitHub App token。原因有两个：合并结果可能修改 `.github/workflows/`，需要对应的写权限；用 `GITHUB_TOKEN` 创建的 PR 不会触发其他 workflow。
- 取最新的三段式上游 tag（`grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | tail -1`）。如果它已经是 HEAD 的祖先，就跳过。
- 否则在 `sync/<tag>` 分支上执行 `git merge --no-ff`：
  - 合并成功就推送并开 PR，PR 正文附上 `sync-report.sh` 生成的报告。
  - 有冲突就执行 `merge --abort`，开一个 `sync-conflict` issue 列出冲突文件（要做去重）。
- `sync-report.sh` 关注这些文件：`release.yml`、`docker.yml`、`Dockerfile*`、`install.sh`、`s-ui.sh`、`s-ui.service`、`entrypoint.sh`、`service/update*.go`、`service/upgrade.go`、`database/backup.go`、`cmd/migration/`、`go.mod`。其中 `go.mod` 看的是 sing-box 版本，`cmd/migration/` 有新的迁移步骤时，必须在演练里覆盖到。

**`fork-ci.yml`**（PR 和 main 都会运行）：

1. 调用上游的 `test.yml`。
2. `policy-check.sh` 静态门禁：
   - unit 里有 `User=s-ui` 和 `ProtectSystem=strict`；
   - 默认路径里不再出现 `/root/cert`；
   - 存在 `releaseRepo` 的 ldflag；
   - workflow 里没有 `releases/latest` 这类不锁版本的下载；
   - P6 的测试存在。
3. **加固冒烟测试**（GitHub 托管的 Ubuntu runner 自带 systemd），用 Fork 的 `install.sh` 非交互安装刚构建的 tarball，然后断言：
   - 运行用户和 `CapEff` 符合预期；
   - 面板能登录、订阅能拉取、备份能下载（覆盖 G1）；
   - 开启 `cache_file` 时核心能启动（覆盖 G2）；
   - root 执行一次 `sui setting -show` 再重启，服务依然能写库（覆盖 G3）；
   - VMess/VLESS 入站回环连通；
   - `systemd-analyze security` 的评分不超过阈值。
4. **迁移回归测试**：用合成的老版本数据库，包括「缺少 version 行，同时存在 `bin/config.json`」这种组合，确认 `sui-update` 会拦截。**不使用真实节点的数据库**，见 5.4。

**`fork-release.yml`**（推送 `v*.*.*.*` tag 时触发）：

- 通过 `environment: release` 设置必需审批人。
- 构建前写入版本号：`echo "${GITHUB_REF_NAME#v}" > config/version`。
- 构建步骤移植自上游的 `build-linux`，只构建需要的架构；libcronet 和 Bootlin 工具链都锁定版本并校验。
- 用 `-ldflags -X ...service.releaseRepo=<owner>/s-ui` 指向 Fork 仓库。
- tarball 里打包 Fork 版的 unit、`profiles/`、`sui-update`、`s-ui.sh`。
- 生成 `SHA256SUMS`，用 `ssh-keygen -Y sign -n s-ui-release` 签名，再用 `actions/attest-build-provenance` 生成来源证明。
- 第三方 action 全部锁定到 commit SHA，交给 Dependabot 维护。

### 5.3 节奏

- 每天自动检查上游。patch 版本 CI 全绿后可以快速合并；minor 版本必须人工 review。
- 上游的安全修复要在 72 小时内发出对应的 Fork 版本。
- 节点侧**不做自动升级**，统一由控制机下发。

### 5.4 公开仓库的注意事项

- **不放任何部署信息**：节点名、IP、域名、端口、拓扑、凭据、真实数据库都不进仓库。运维文档放私有仓库。提交前检查一遍 `git diff --cached`。
- **签名私钥**：只存在 `release` environment 的 secret 里，这个 environment 只允许受保护的 tag 使用，并且需要审批。外部 PR 只走 `pull_request` 触发（拿不到 secrets），**禁止使用 `pull_request_target`**。在仓库设置里打开「外部贡献者的 workflow 需要审批」。
- **许可证**：上游是 GPL-3.0。保留 `LICENSE`，README 开头写明「非官方加固 Fork」以及改动说明（GPL-3.0 §5a）。公开源码本身就满足源码提供义务。Go 模块路径保持 `github.com/alireza0/s-ui` 不变，以减少 diff。
- **支持预期**：README 写明「自用维护，不承诺支持」，可以关闭 Issues。
- 提交邮箱用 GitHub noreply 地址（本机已配置）。


### 5.5 实现情况（2026-10-29）与维护者设置

**和 5.2 设计的差异**：

| 设计 | 实现 | 原因 |
| :--- | :--- | :--- |
| 同步用 GitHub App token | 用细粒度 PAT，放在 secret `SYNC_TOKEN` | 单人维护，App 的设置和轮换成本不值得。没有这个 secret 时只出报告，不推送 |
| 冲突时开 `sync-conflict` issue | 让这次运行失败，报告写进运行摘要 | 这个仓库是 GitHub fork，Issues 默认关闭；定时任务失败会发邮件给维护者 |
| 冒烟测试覆盖 G1–G3、VMess 回环、安全评分阈值 | 覆盖：运行身份、`CapEff=0x400`、二进制属主、面板登录后下载备份（G1）、root 跑 CLI 再重启后库仍归 s-ui（G3）、`sui-update` 拒绝坏签名、重装、坏版本自动回滚。`systemd-analyze security` 只打印不设阈值 | G2（`cache_file`）和入站回环要先通过 API 写配置，留到后面补 |
| 打包 7 个架构 | 只打 amd64、arm64（都带 naive） | 自用节点只有这两种；需要时把 upstream 的 Bootlin 步骤搬过来 |
| `releaseRepo` ldflag 门禁 | 2026-11-22 起检查：P1/P1b 代码在，`fork-ci.yml`、`fork-release.yml` 都传 `service.releaseRepo=${{ github.repository }}` | 上游 v1.6.7 发布了 #1298，随 v1.6.8 合并落地 |

**实现文件**：

- `packaging/hardened/package.sh`：CI 和发布共用的打包脚本。tarball 里是 `s-ui/{sui, s-ui.sh, s-ui.service, sui-update, release-signers, profiles/}`，属主和 mtime 固定。
- `packaging/hardened/ci/policy-check.sh`：静态门禁。unit 的加固项、`/root/cert` 不回潮、`SUI_REPO` 指向 Fork、P2/P6/P7 的代码和测试还在、信任锚存在、`fork-*.yml` 里所有 action 都锁定到 commit SHA、没有 `releases/latest`、没有 `pull_request_target`。改坏 unit 或把 action 改回 tag 时，它确实会失败（已做变异测试）。
- `packaging/hardened/ci/smoke.sh`：在 CI 的 systemd runner 上用 `install.sh`（`SUI_LOCAL_DIR`）安装刚构建的 tarball，再测 `sui-update`。签名用一次性钥匙，通过 `SUI_UPDATE_CONF` 指过去。**会破坏主机上的 s-ui，只能在 CI 里跑。**
- `packaging/hardened/ci/sync-report.sh`：两个上游 tag 之间的提交、Fork 关注文件的改动、sing-box 版本、新增的迁移文件。
- `.github/workflows/fork-ci.yml`：push 到 `main` 或 `ci/**`、PR、手动触发。`test.yml` 在 PR 上自己会跑，所以 Fork CI 只在非 PR 时调用它。
- `.github/workflows/fork-release.yml`：只认四段式 tag，tag 必须在 `main` 上；构建前把版本写进 `config/version`；签名后用仓库里的 `release-signers` 验一遍，防止 secret 放错钥匙；生成 build provenance；用 `gh release create --verify-tag` 发正式版（不是 prerelease，这样 `releases/latest` 才找得到）。手动触发时只构建不发布。
- `.github/workflows/fork-upstream-sync.yml`：每天 03:17 UTC。上游 tag 抓到 `refs/tags/upstream/*` 命名空间，不和 Fork 自己的 tag 混在一起。`sync/<tag>` 分支已经存在时跳过。
  - 上游 tag 只在 runner 里抓进 `refs/tags/upstream/*`，**不推回** origin，所以 `ls-remote` 看不到它们是正常的。
  - GitHub 的定时任务实际在 10:00–12:00 UTC 才启动。
  - **2026-11-01 到 11-21 每天失败**：v1.6.7、v1.6.8 在 `install.sh`、`s-ui.sh` 上和 P4/P8 冲突，按设计让运行失败等人处理，但没人处理。`SYNC_TOKEN` 是配好的。现在错误注解里直接列出冲突文件（失败邮件和公开 API 都能看到）。冲突时的处理：本地在 `ci/**` 分支手工合并，跑绿 Fork CI，再由维护者合进 `main`；`main` 包含该 tag 后任务自动恢复。详见 `PATCHES.md` 的「Upstream sync v1.6.6 -> v1.6.8」。

**维护者一次性设置**（GitHub 网页上操作）：

1. Settings → Environments → 新建 `release`：
   - Required reviewers 填自己；
   - Deployment branches and tags 只允许 tag `v*.*.*.*`；
   - 添加 secret `SUI_RELEASE_SIGNING_KEY`，值是签名私钥文件的完整内容（公钥在 `packaging/hardened/release-signers`）。
2. Settings → Secrets and variables → Actions → 添加 `SYNC_TOKEN`：细粒度 PAT，只授权这个仓库，Contents、Pull requests、Workflows 三项读写。
3. Settings → Actions → General → Fork pull request workflows：要求所有外部贡献者的运行都先审批。
4. 上游 `release.yml`、`docker.yml` 保持 Disabled（2026-10-29 已完成）。
5. 签名私钥只放在 `release` environment 和密码管理器里，不在任何仓库或磁盘上长期保留。

---

## 6. 迁移方法（通用部分；具体节点批次见私有运维仓库）

### 6.1 Stage 0：只读盘点

每台节点采集以下信息（具体脚本在运维仓库）：

- 二进制版本 `sui -v`，以及 **DB 里 `settings.version` 的值（这一行是否存在）**；
- `bin/config.json` 是否存在；
- 是否还残留旧的 `sing-box.service`；
- 安装方式和 `systemctl cat s-ui`；
- 进程的 Uid 和 `CapEff`；
- 面板、订阅、入站的端口和监听地址；
- 配置里用到的、需要额外能力的功能（tun、tproxy、redirect、routing_mark、default_mark、ntp）；
- `cache_file`、`log.output`、本地 rule-set 是否用了相对路径；
- 证书路径；
- 防火墙实际放行范围。

### 6.2 Stage 1：Drop-in 降权（官方二进制）

在 drop-in 里补上 `WorkingDirectory`、`ExecStartPre=+chown`，以及按节点确定的能力档案。每天处理一台。首台实验节点是 1.5.1，其他版本的写盘路径要在金丝雀上确认；盘点出 `log.output` 等写到 db 目录以外的配置时，要么改配置，要么在 drop-in 里加对应的 `ReadWritePaths`。

### 6.3 Stage 2：升级到 Fork（版本对齐和加固拆成两步）

1. **离线演练**（7.3）通过后才能动节点。
2. **Step A：对齐版本**：`sui-update --binary-only --version <目标>`，只换二进制并执行 migrate，unit 不变。观察 24 到 72 小时。已经套了 drop-in 的 1.6.x 节点，这一步就是同版本换成 Fork 构建。
3. **Step B：切换加固 unit**：执行 `sui-update`（不带 `--binary-only`），装上 Fork unit 和能力档案。观察 24 到 72 小时。
4. 可以从任意旧版本**一步跳到目标版本**，不用逐个版本升级，因为迁移链是累积执行的（7.1）。前提是演练通过。
5. **回滚**：`sui-update` 会自动回滚；也可以手动恢复 `sui.prev`、DB 备份和 unit。迁移只能往前，**跨版本回滚时必须同时恢复数据库**。

### 6.4 Stage 3：收口与巡检

- 菜单里不再有任何指向 `alireza0` 的入口。
- 每周巡检，以下任一情况都要告警：
  - 进程不是 s-ui 用户；
  - `CapEff` 和档案不一致；
  - drop-in 缺失；
  - 二进制哈希不在签名清单里；
  - 证书剩余有效期少于 14 天。

### 6.5 风险矩阵

| 风险 | 触发场景 | 防范 |
| :--- | :--- | :--- |
| 老节点迁移时删表 | 存在 `bin/config.json`，同时缺少 version 行 | 盘点；`sui-update` 迁移前检查并拦截；先归档 `bin/` |
| 旧配置和新版 sing-box 不兼容 | 跨多个版本升级 | 离线演练，确认核心能起来 |
| DB 属主变成 root | 以 root 执行菜单或官方 `install.sh` | `ExecStartPre=+chown` 自愈；CLI 走 `runuser`；巡检 |
| 误装回官方版本 | 习惯性执行上游的安装命令 | drop-in 依旧生效；巡检时用哈希识别；菜单去掉官方入口 |
| 能力授予得太少 | 节点配置里实际用到了 TUN 或 routing_mark | 盘点时检测；金丝雀验证；回滚时删掉对应档案即可 |
| 证书续期后读不到 | 新证书的权限或文件名变了 | 固定文件名、组可读、原子写入；有效期探针 |
| Fork 跟进滞后 | 上游修复了安全问题 | 每日同步 PR；72 小时 SLA；尽量把补丁提交上游 |
| 供应链 | latest 下载、第三方 action、签名私钥泄露 | 锁定版本和 SHA；release environment 审批；节点只信任 `release-signers` |

---

## 7. 版本差异与数据库迁移

数据迁移**只在执行 `sui migrate` 时运行**（`cmd/cmd.go:105`，`install.sh:386` 每次安装或更新都会调用）。服务启动时只做 gorm 的 `AutoMigrate` 表结构同步（`database/db.go:121`）。`MigrateDb`（`cmd/migration/main.go`）读取 `settings.version`，然后依次执行所有比它新的迁移步骤：1.1、1.2、1.3、1.5.1、1.5.2、1.6.0、1.6.1、1.6.3、1.6.4。所以**从任何旧版本都可以一步跳到最新**。1.6.x 的迁移都有「重复执行」测试（`*_Replayed`）。

### 7.1 H1：遗留的 `bin/config.json` + 缺失的 version 行 → 删表重建

- 1.2 以前的版本把 sing-box 配置放在 `/usr/local/s-ui/bin/config.json`。`install.sh:462-470` 升级时只删掉 `bin/sing-box` 等二进制，然后打印一条警告，**`config.json` 会一直留着**。
- DB 版本为空时，`MigrateDb` 会把遗留迁移链从头跑一遍（`main.go` 中 `dbVersion == ""` 的分支）。其中 `to1_2` 一旦找到 `bin/config.json`，就会**删掉 inbounds、outbounds、endpoints 三张表，再用这个旧文件重建**（`cmd/migration/1_2.go:46-47, 128-129`）。也就是说，配置会被静默回退到很多年前。
- version 行缺失的来源：v1.6.1 以前，`s-ui setting -reset`（菜单里的重置设置）会删除**所有** settings 行，包括 version 行（v1.6.0 的 `service/setting.go:114-117`）。旧版 migrate 只做 UPDATE，不会补回这一行。这个问题在 `9ec56e9`（v1.6.1）修复。
- **结论**：在官方版本上，低于 1.6.1 的节点升级前必须检查这两个条件。
- **Fork 的修复（P7）**：version 行缺失时，先看 inbounds、outbounds、endpoints 里有没有数据。1.1 没有这三张表；只要其中任一张有数据，就说明是 1.2 以后的库，跳过 1.1/1.2 遗留迁移，从 1.3 起重放（与上游在这种情况下的行为一致，只是去掉了删表）。真正的 1.1 库这三张表不存在，或者是新二进制提前启动时建出来的空表，仍会正常走遗留迁移。回归测试 `TestMigrateDbMissingVersionKeepsTables` 已确认：去掉这个判断时测试会失败。

### 7.2 H2：四段式版本号和迁移代码的版本解析不兼容（Fork 自身问题）

`cmd/migration/main.go:166-182` 的 `parseVersion` 用 `strings.SplitN(v, ".", 3)` 拆分版本号，`1.6.6.1` 会被拆成 `["1","6","6.1"]`。`Atoi("6.1")` 失败后提前返回，结果是 `[1,6,0]`。后果是：每次 Fork 升级时，1.6.1 及以后的迁移都会**重放一遍**。它们有重放测试，所以不会立刻出事，但这不是我们想要的行为。

P6 修复方法：改成 `strings.Split`，只取前三段，忽略后面的部分。另外补两个测试：`compareVersions("1.6.6.1", "1.6.4") > 0`，以及 `compareVersions("1.6.6.1", "1.6.6") == 0`。修复后，Fork 版本之间切换（例如 1.6.6.1 升到 1.6.6.2）只会更新 version 行；误装回上游同版本（1.6.6）时，也不会执行任何迁移步骤。

面板的新版本提醒（`service/update.go:136`）和 tag 正则本来就支持任意段数，不需要改。

### 7.3 离线演练（每台节点升级前都要做；在私有环境执行，不能在公开 CI 上跑）

1. **在节点上做只读的一致性快照**，不写生产库，也**不要用 `sui backup`**，因为它会以 root 身份执行 InitDB：

   ```bash
   python3 -c "import sqlite3; s=sqlite3.connect('file:/usr/local/s-ui/db/s-ui.db?mode=ro', uri=True); d=sqlite3.connect('/root/sui-rehearsal.db'); s.backup(d); d.close()"
   ```

   快照里有用户的 UUID 和密码，只能存放在私有环境里，用完就删。如果节点上有 `bin/config.json`，也一起取回来，这样才能复现 H1。
2. 在隔离的测试虚机上，用目标版本的二进制执行迁移：

   ```bash
   SUI_DB_FOLDER=/opt/rehearsal/<node>/db ./sui migrate
   ```

   然后把这份副本里的 `webCertFile`、`webKeyFile`、`subCertFile`、`subKeyFile` 清空，避免因为测试机上没有证书文件而产生干扰。
3. **放在没有外网的网络命名空间里启动**：

   ```bash
   unshare --net sh -c 'ip link set lo up; SUI_DB_FOLDER=... timeout 60 ./sui'
   ```

   ⚠️ **不能让演练实例连到外网**。节点配置里的 WireGuard 端点之类会用真实密钥去握手，对端会把 endpoint 漫游到测试机上，生产隧道就断了。
4. 判定标准：
   - 迁移没有报错；
   - 核心启动日志里没有 error 或 fatal；
   - 端口全部监听（`ss -tlnp`）；
   - 迁移前后 inbounds、outbounds、endpoints 的 `type`/`tag` 清单一致，或者差异都能解释。

---

## 8. 里程碑

| 周 | 内容 |
| :--- | :--- |
| W1 | Stage 0 盘点（含版本和 H1 检查）；1.6.x 节点推送 Stage 1 drop-in |
| W1–2 | 建立公开 Fork：P1 到 P6、`packaging/hardened/`、`fork-ci.yml`；把 P1、P1b、P2、P3 提交上游 |
| W2–3 | `fork-release.yml`、签名、`sui-update`、`fork-upstream-sync.yml`；准备演练环境；金丝雀节点上线 `v1.6.6.1` |
| W3–5 | 按批次推进 Step A 和 Step B；Stage 3 收口与巡检 |

## 9. 决策记录

| 事项 | 结论 |
| :--- | :--- |
| 发布渠道 | **公开 Fork**，使用 GitHub Releases（2026-10-29） |
| 默认 capability | **只给 `CAP_NET_BIND_SERVICE`**，其他按节点追加（2026-10-29） |
| Docker | **不做**。节点都是脚本安装，3.4 只作为上游 PR 草案（2026-10-29） |
| 面板升级按钮（方案 C） | 暂不做，等方案 B 稳定后再评估 |

## 附录：参考

- moby PR #36587 — <https://github.com/moby/moby/pull/36587>
- moby issue #45491 — <https://github.com/moby/moby/issues/45491>
- Docker 非 root 加 CAP_NET_ADMIN 的实测 — <https://marcoguerri.github.io/2023/10/13/capabilities-and-docker.html>
- setpriv(1) — <https://man7.org/linux/man-pages/man1/setpriv.1.html>
