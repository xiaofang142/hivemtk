function build(K) {
  const z = {}
  const e = {}
  const j = {}
  const a = {}
  for (const k in K) {
    z[k] = k
    e[k] = K[k][0]
    j[k] = K[k][1]
    a[k] = K[k][2]
  }
  return { zh: z, en: e, ja: j, ar: a }
}

export default build({
  '项技术特点': ['Technical Highlights', '技術的特徴', 'سمات تقنية'],
  '项能力': ['Capabilities', '機能', 'قدرات'],
  '层架构': ['Layer Architecture', '層アーキテクチャ', 'بنية طبقية'],
  '关键机制': ['Key Mechanisms', '主要メカニズム', 'الآليات الرئيسية'],
  '技术焦点': ['Technical Focus', '技術フォーカス', 'التركيز التقني'],
  '基于当前代码': ['Based on Current Code', '現在のコードに基づく', 'بناءً على الكود الحالي'],
  '统一消息总线与可核对接口': ['Unified Message Bus and Verifiable APIs', '統一メッセージバスと検証可能な API', 'ناقل رسائل موحد وواجهات API قابلة للتحقق'],
  '从接入鉴权、协议归一、消息落库到 outbox 投递回执，关键链路均可在 user-server 源码中核对。': ['From access auth, protocol normalization, message persistence to outbox delivery ack, key paths can be verified in user-server source code.', '接続認証、プロトコル正規化、メッセージ永続化から outbox 配信 ack まで、主要経路は user-server ソースコードで検証できます。', 'من مصادقة الوصول وتطبيع البروتوكول واستمرار الرسائل إلى إقرار تسليم outbox، يمكن التحقق من المسارات الرئيسية في كود user-server.'],
  'HiveMTK · 私域运营系统': ['HiveMTK · Private Domain Operations System', 'HiveMTK · プライベートドメイン運用システム', 'HiveMTK · نظام عمليات النطاق الخاص'],
  '模块化架构 · 统一消息总线 · 可核对的技术事实': ['Modular Architecture · Unified Message Bus · Verifiable Technical Facts', 'モジュール型アーキテクチャ・統一メッセージバス・検証可能な技術事実', 'بنية معيارية · ناقل رسائل موحد · حقائق تقنية قابلة للتحقق'],
  'AGPL-3.0 开源 · 私有化部署': ['AGPL-3.0 Open Source · Private Deployment', 'AGPL-3.0 オープンソース・プライベート展開', 'AGPL-3.0 مفتوح المصدر · نشر خاص'],
  'Go 后端 · Vue 管理端': ['Go Backend · Vue Admin', 'Go バックエンド・Vue 管理画面', 'خلفية Go · إدارة Vue'],
  '用户端技术架构': ['User-Side Technical Architecture', 'ユーザー側技術アーキテクチャ', 'البنية التقنية لجانب المستخدم'],
  'HiveMTK 是面向私域运营场景的用户端系统，由 Go user-server、Vue user-web、浏览器扩展与可选 WebEmbed 组成。系统以统一消息总线收敛多渠道入站，使用 message_hub 作为消息落点，通过 HTTP outbox 轮询、commit permit 与 ack 完成可靠出站。': ['HiveMTK is a user-side system for private-domain operations, composed of Go user-server, Vue user-web, browser extension, and optional WebEmbed. It converges multi-channel inbound through a unified message bus, uses message_hub as the message landing point, and completes reliable outbound delivery through HTTP outbox polling, commit permit, and ack.', 'HiveMTK はプライベートドメイン運用向けのユーザー側システムで、Go user-server、Vue user-web、ブラウザ拡張、任意の WebEmbed で構成されます。統一メッセージバスでマルチチャネル受信を収束し、message_hub をメッセージ保存先とし、HTTP outbox ポーリング、commit permit、ack で信頼性のある送信を行います。', 'HiveMTK هو نظام جانب مستخدم لعمليات النطاق الخاص، يتكون من Go user-server وVue user-web وامتداد المتصفح وWebEmbed الاختياري. يوحد الوارد متعدد القنوات عبر ناقل رسائل موحد، ويستخدم message_hub كنقطة هبوط للرسائل، ويكمل التسليم الصادر الموثوق عبر استطلاع HTTP outbox وتصريح commit وack.'],
  '查看技术说明': ['View Technical Overview', '技術説明を見る', 'عرض النظرة التقنية'],
  '查看功能模块': ['View Feature Modules', '機能モジュールを見る', 'عرض وحدات القدرات'],
  '部署指南': ['Deployment Guide', 'デプロイガイド', 'دليل النشر'],
  '功能模块': ['Feature Modules', '機能モジュール', 'وحدات القدرات'],
  '后端分层': ['Backend Layers', 'バックエンド層', 'طبقات الخلفية'],
  '入站链路': ['Inbound Channels', '受信経路', 'قنوات الوارد'],
  '出站传输': ['Outbound Transport', '送信転送', 'النقل الصادر'],
  '7 基础 + 17 可选': ['7 Base + 17 Optional', '7 基礎 + 17 任意', '7 أساسية + 17 اختيارية'],
  'Router 到 Model': ['Router to Model', 'Router から Model まで', 'من Router إلى Model'],
  'SageX / Bridge / Webhook / WebEmbed': ['SageX / Bridge / Webhook / WebEmbed', 'SageX / Bridge / Webhook / WebEmbed', 'SageX / Bridge / Webhook / WebEmbed'],
  'outbox poll + ack': ['outbox poll + ack', 'outbox poll + ack', 'outbox poll + ack'],
  '统一消息总线': ['Unified Message Bus', '統一メッセージバス', 'ناقل رسائل موحد'],
  '不同客户端协议归一为 channelgw.IngestMessage，进入统一 ingress 处理。': ['Different client protocols normalize to channelgw.IngestMessage and enter unified ingress processing.', '異なるクライアントプロトコルを channelgw.IngestMessage に正規化し、統一 ingress 処理に入ります。', 'يتم تطبيع بروتوكولات العملاء المختلفة إلى channelgw.IngestMessage وتدخل معالجة ingress الموحدة.'],
  '可核对 API': ['Verifiable APIs', '検証可能な API', 'واجهات API قابلة للتحقق'],
  'Gateway、Outbox、Commit、Ack、WebEmbed 接口字段与状态以当前代码为准。': ['Gateway, Outbox, Commit, Ack, and WebEmbed fields and states follow the current code.', 'Gateway、Outbox、Commit、Ack、WebEmbed のフィールドと状態は現在のコードに従います。', 'تتبع حقول وحالات Gateway وOutbox وCommit وAck وWebEmbed الكود الحالي.'],
  '模块化能力': ['Modular Capabilities', 'モジュール型機能', 'قدرات معيارية'],
  '模块注册表定义基础与可选能力，依赖与启用状态由后端控制。': ['The module registry defines base and optional capabilities; dependencies and enablement are controlled by the backend.', 'モジュールレジストリは基礎機能と任意機能を定義し、依存関係と有効化はバックエンドで制御されます。', 'يحدد سجل الوحدات القدرات الأساسية والاختيارية؛ ويتم التحكم في الاعتماديات والتفعيل بواسطة الخلفية.'],
  '技术特点': ['Technical Characteristics', '技術的特徴', 'الخصائص التقنية'],
  '面向企业评估的': ['For Enterprise Evaluation', '企業評価向けの', 'للتقييم المؤسسي'],
  '可核对实现': ['Verifiable Implementation', '検証可能な実装', 'تنفيذ قابل للتحقق'],
  '聚焦当前代码可验证的架构、数据流与接口契约，避免夸大未实现或未核实能力。': ['Focuses on architecture, data flow, and interface contracts verifiable in current code, avoiding exaggerated or unverified capabilities.', '現在のコードで検証可能なアーキテクチャ、データフロー、インターフェース契約に焦点を当て、誇張または未検証の機能を避けます。', 'يركز على البنية وتدفق البيانات وعقود الواجهات القابلة للتحقق في الكود الحالي، مع تجنب القدرات المبالغ فيها أو غير المثبتة.'],
})