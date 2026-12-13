const translations = {
  '多渠道消息': ['Every channel.', '複数のチャネルを', 'كل القنوات'],
  '一个收件箱': ['One inbox.', 'ひとつの受信箱に', 'في صندوق واحد'],
  'AI 查知识库辅助回复，团队随时接手跟进。': ['AI finds answers in your knowledge base. Your team can take over at any time.', 'AI がナレッジベースから回答を探し、必要なときは担当者が会話を引き継げます。', 'يبحث الذكاء الاصطناعي عن الإجابات في قاعدة المعرفة، ويمكن لفريقك متابعة المحادثة في أي وقت.'],
  '官网导航': ['Main menu', 'メインメニュー', 'القائمة الرئيسية'],
  '集中收件': ['Inbox', '受信箱', 'الوارد'],
  '顾客': ['Customer', 'お客様', 'العميل'],
  '周六能到店试骑吗？': ['Can I take a test ride on Saturday?', '土曜日にお店で試乗できますか？', 'هل يمكنني تجربة الدراجة يوم السبت؟'],
  'AI 辅助': ['AI assist', 'AI サポート', 'مساعدة ذكية'],
  'AI 查到的营业时间': ['Shop hours found by AI', 'AI が調べた営業時間', 'ساعات العمل التي وجدها الذكاء الاصطناعي'],
  '周六 10:00–18:00 营业。': ['Open Saturday, 10 am to 6 pm.', '土曜日は10時から18時まで営業。', 'السبت من 10 صباحًا إلى 6 مساءً.'],
  '人工跟进': ['Follow-up', '担当者の対応', 'متابعة الفريق'],
  '店员': ['Shop assistant', '店舗スタッフ', 'موظف المتجر'],
  '可以，周六上午 10 点见！': ['Yes! See you Saturday at 10 am.', 'はい、土曜の朝10時にお待ちしています！', 'بالتأكيد، نراك السبت الساعة 10 صباحًا!'],
  '从顾客咨询到预约试骑': ['From first question to test ride booking', 'お問い合わせから試乗のご予約まで', 'من استفسار العميل إلى حجز تجربة الدراجة'],
  '暂停短片': ['Pause video', '動画を一時停止', 'إيقاف الفيديو مؤقتًا'],
  '播放短片': ['Play video', '動画を再生', 'تشغيل الفيديو'],
  '重播短片': ['Replay video', '動画をもう一度再生', 'إعادة تشغيل الفيديو'],
  '短片进度': ['Video progress', '動画の再生位置', 'تقدم الفيديو'],
  '每条消息都会由 AI 回复吗？': ['Does AI reply to every message?', 'すべてのメッセージに AI が返信しますか？', 'هل يرد الذكاء الاصطناعي على كل رسالة؟'],
  '不会。你可以按渠道和会话设置回复规则，也可以由团队直接接手。': ['No. Set reply rules for each channel and conversation, or have your team take over.', 'いいえ。チャネルや会話に応じて返信ルールを設定でき、担当者が直接対応することもできます。', 'لا. يمكنك تحديد قواعد الرد حسب القناة والمحادثة، أو إسنادها مباشرةً إلى فريقك.'],
  '先用基础模块管理客户、会话和知识库，再按需开通 AI、营销触达等功能。': ['Start with customers, conversations and a knowledge base. Add AI or outreach when you need them.', 'まずは基本モジュールで顧客、会話、ナレッジベースを管理し、必要に応じて AI や配信機能を追加できます。', 'ابدأ بإدارة العملاء والمحادثات وقاعدة المعرفة، ثم أضف الذكاء الاصطناعي أو التواصل التسويقي حسب الحاجة.'],
}

export default Object.fromEntries(['zh', 'en', 'ja', 'ar'].map((locale, index) => [
  locale,
  Object.fromEntries(Object.entries(translations).map(([key, variants]) => [key, index ? variants[index - 1] : key])),
]))
