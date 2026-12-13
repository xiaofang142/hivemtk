# 用户端回归环境与脚本

逐页操作和证据要求见[页面回归手册](../../docs/verification/ui-audit-playbook.md)。从[路由清单](../../router-list.md)选择页面，按 [API 清单](../../docs/verification/api-list.md)核对请求。

## 核对本地环境

| 形态 | 前端 → 后端 | 数据库 | 服务端环境 | `/api/public/config` |
| --- | --- | --- | --- | --- |
| 独立部署 | 8320 → 8314 | `user_db_standalone` | `TENANT_MODE=off`、`PLATFORM_ENABLED=false` | `tenant_mode=false`、`edition=opensource` |
| 多租户 | 8321 → 8204 | `user_db` | `TENANT_MODE=on`、`PLATFORM_ENABLED=true` | `tenant_mode=true`、`edition=saas` |

两种形态共用 `user-server` 二进制。独立部署用 `CONFIG_PATH` 和 `INSTALL_LOCK_PATH` 指定独立配置与安装锁。核对前端代理指向、后端 `/health` 返回 200 和上表中的公开配置，再按实际实例、租户与角色准备测试记录。

## 更新清单

在用户端仓库根执行命令。更新前备份清单，更新后比较差异，确认已有勾选、问题描述和实测证据均保留。

- 路由变动时运行 `python3 scripts/gen_router_list.py --out router-list.md`。单项核对后用 `scripts/mark.py` 记录结果。
- 接口变动时运行 `node user-web/scripts/gen_api_list.cjs`。按源文件、方法名、HTTP 动词和路径核对原有结果。
- 单页辅助模块地址可用 `HELPERS="file://$(pwd)/scripts/regression/ego-helpers.mjs"` 获取。使用 ego-browser 逐个指定元素，禁止自动枚举或批量点击。

## 容易遗漏的回归场景

- **身份与权限**。分别核对独立部署管理员、租户管理员、游客、零菜单和部分授权角色。游客进入受保护页应跳转登录，对应接口应拒绝未授权请求。零菜单用户落到个人资料页，部分授权用户落到首个可用菜单。核对未启用模块的降级提示与越权访问的拒绝结果。
- **空数据**。短链成功响应中的 `list: null` 应显示空列表。消息中心缺少 `platforms` 时显示空选项。请求失败仍须提示错误。
- **静态资源和升级**。Go 托管时检查 `sw.js`、`workbox-*.js`、`version.json` 和 `manifest.webmanifest` 的状态、MIME 类型及 `Cache-Control: no-cache`，防止返回 SPA 首页。`version.json` 不应进入 `sw.js` 的预缓存。升级后比对线上 `buildId`、客户端版本和当前构建的资源清单。
