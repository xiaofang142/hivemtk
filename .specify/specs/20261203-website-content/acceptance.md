# 官网内容生产验收

日期：2026-12-03。官网：`https://xapptool.cn`。官网产物提交：`ac9ebaacabe867b6a7335fb7fafd82124f6d7358`。

## 交付与验收

| 项目 | 结果 | 主要证据 |
|---|---|---|
| 多层级架构图 | 首页与文档复用，接入端、后端五层、存储及方向箭头清晰 | `online-architecture-zh.png`、`online-architecture-mobile-ar.png` |
| 消息总线流向图 | 入站与出站清晰；commit 未开放边界以虚线标明 | `online-message-flow-zh.png`、`online-message-flow-mobile-ar.png` |
| 客户文字清理 | 去除来源展开、核对日期、修订与编辑过程说明；保留真实接口约束 | `online-home-zh.json`、`online-docs-zh.json` |
| 六节技术导航 | 逐节点击，目标定位约 80px，当前章节标记正确 | 六份 `online-anchor-*.json` |
| 四语与手机 | 中文、英文、日文、阿拉伯文逐项切换；375px 阿语文档与首页 scrollWidth=375 | `online-docs-en.json`、`online-docs-ja.json`、`online-docs-mobile-ar.json`、`online-experience-mobile.json` |
| 在线体验 | 桌面及手机入口实际到达 work.xapptool.cn 应用页面 | `online-experience-desktop.json`、`online-experience-mobile.json` |
| 客服开关 | 保留旧缓存加载带版本引导，鼠标及键盘开关状态同步 | `widget-cache-online-loaded.json`、`widget-cache-online-closed.json`、`widget-cache-keyboard-closed.json` |
| 自动测试 | 23 项通过，0 失败；新增缓存回归已先观察预期失败 | `widget-cache-tests.log`、`widget-cache-red.log` |
| 翻译与构建 | MISSING_UNIQ=0、PARITY_INCOMPLETE=0，生产构建成功 | `widget-cache-i18n.log`、`widget-cache-build.log` |
| 公网与生产目录 | 161 个文件全部 200 且哈希一致；首页及 8 页面 200，未知路径 404；保留原 `.user.ini` | `public-verification.json`、`content-production-verification.json` |

上表证据位于 `/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/website-production-release-20261203/`。图示、语言、导航与体验入口在内容版本 a02ade72a 上逐项验证；最终 ac9ebaaca 仅改变十份 HTML 的客服引导版本地址，其余 151 个产物哈希保持一致，随后重新完成全量公网核验及客服真实复验。

## 发布范围与限制

两远端 master 已接收本轮官网提交。仅部署 `website/dist`，无新增运行依赖，未修改或发布后端、扩展及共享客服 SDK，未输入或发送消息。在线体验复用已有登录态，不据此承诺匿名免登录或目标应用的手机适配。静态协议与页面检查不等同于后端端到端联调。

原本地主工作区仍处于其他会话未完成的合并中，T05 本地主干集成与回归保留待办；其索引、文件与合并状态未被接管。原未提交测试文件 SHA-256 保持 `b8ab4b6cd528feb778a8a64e6836a482bb967ad598035616dc657fd9af2e32f4`。发布工作树与相关分支保留，待安全集成后清理。旧备份保留，回滚资料见 [rollback.md](rollback.md)。知识图重建因缺少 graphify 模块未完成，未安装新依赖。
