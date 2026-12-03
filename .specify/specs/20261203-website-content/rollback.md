# 官网发布与回滚记录

日期：2026-12-03。部署目标：`mtk-prod`，SSH 端口 `57122`，目录 `/www/wwwroot/hivemtk/website/`。

## 当前发布

- 官网产物提交：`ac9ebaacabe867b6a7335fb7fafd82124f6d7358`。
- 最终上传时间：`2026-12-03T01:00:52.957034+00:00`。
- 产物 161 个文件；保留目标 `.user.ini`。最终公网与生产目录文件哈希一致。
- 客服引导地址：`/widget-init.js?v=a91616c063b1`。
- 本轮内容及缓存修复均未修改 Nginx、共享客服 SDK 或后端。

## 可用备份

| 用途 | 备份 | SHA-256 |
|---|---|---|
| 仅撤回客服缓存版本修复，保留新图示和内容 | `/var/backups/hivemtk/website-widget-cache-before-20261203-090051.tar.gz` | `c16035bb7416b3f2cf6d6e7d2fb503cdca5589d86e152a817cf16fa6c63cb7dc` |
| 撤回本轮图示与客户内容，恢复此前官网 | `/var/backups/hivemtk/website-content-before-20261203-083938.tar.gz` | `18475419db6ecf49bb3dd3f61ed0b17bc7da31066c4db7fd98667e5d35fe215f` |

上述备份在上传前创建，并通过 tar 完整性与 SHA-256 检查。历史 Nginx 备份为 `/var/backups/hivemtk/website-nginx-before-20261203-073005.conf`；本轮没有恢复或覆盖它。未删除旧备份。

## 必要时的回滚步骤

先确认需要回退的范围，核对所选备份 SHA-256，再解压到独立临时目录。检查其中 `website/` 内容，仅将该目录同步到官网部署目录，保留 `.user.ini`；不得操作相邻服务目录。随后核对正常页面 200、未知路径 404、资源哈希、图示与客服开关，并记录实际恢复版本。

缓存修复回滚会恢复固定引导 URL，原缓存问题可能重现。以上为已准备的恢复路径，未实际执行回滚，不声称已做恢复演练。`.user.ini` 应保持 SHA-256 `fced9705675d066c2bb60546c6007c63135029430b26b03766634311491ac233`。
