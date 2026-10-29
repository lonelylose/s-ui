# Systemd Capability Profiles for s-ui

These drop-in profiles customize Linux capabilities granted to the `s-ui` systemd service.

By default, `s-ui.service` runs as unprivileged user `s-ui` with `CAP_NET_BIND_SERVICE` (allowing inbounds on privileged ports < 1024, e.g. 80 and 443).

## Available Profiles

- **`cap-none.conf`**: Use when all panel and proxy inbounds listen on unprivileged ports (>= 1024). Clears all capability bounding and ambient sets.
- **`cap-net-admin.conf`**: Grants `CAP_NET_BIND_SERVICE` and `CAP_NET_ADMIN`. Required for advanced networking features such as TUN inbounds, TPROXY, redirect inbounds, or packet marking (`routing_mark` / `default_mark`). Should never be applied on hosts running other nftables/XDP/routing software unless explicitly required.

## Installation

Install the chosen profile as a systemd drop-in configuration:

```bash
install -D -m 644 <profile>.conf /etc/systemd/system/s-ui.service.d/20-cap.conf && systemctl daemon-reload && systemctl restart s-ui
```

For example, to apply `cap-net-admin.conf`:

```bash
install -D -m 644 cap-net-admin.conf /etc/systemd/system/s-ui.service.d/20-cap.conf && systemctl daemon-reload && systemctl restart s-ui
```

## Verification

Verify the running `sui` process UID and effective capabilities:

```bash
grep -E 'Uid|CapEff' /proc/$(pgrep -x sui)/status
```
