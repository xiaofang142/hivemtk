export const reachPipelineEditorMessages = {
  zh: { pipelineEditor: {
    validGraph: '校验通过',
    linearHint: '按连线顺序执行。点击或拖入步骤，再从右侧连接点连接到下一步左侧；选择步骤可更换类型或删除。必须包含发送执行步骤。',
    emptyGraph: '请添加并连接至少一个步骤；空画布不能保存。',
    branchGraph: '流水线仅支持顺序步骤，请移除分支或合流连线。',
    cyclicGraph: '步骤存在环状连线，请移除回路。',
    disconnectedGraph: '请将全部步骤连接成一条完整的顺序链。',
    invalidGraph: '连线引用了无效步骤，请删除无效连线后重新连接。',
    unknownStep: '不支持的步骤：{step}。已保留原值，请明确更换或移除该步骤后再保存。',
    selectStep: '点击画布中的步骤进行编辑',
    stepKind: '步骤类型', removeStep: '移除选中步骤', loading: '正在加载流水线',
    loadFailed: '加载流水线失败', saveFailed: '保存流水线失败',
    configuration: '现有重试与限流配置将随步骤一起保存。',
    invalidChannel: '当前渠道不受流水线支持，请选择其他渠道。'
  } },
  en: { pipelineEditor: {
    validGraph: 'Validation passed',
    linearHint: 'Steps run in connection order. Click or drag a step, then connect its right handle to the next left handle. Select a step to change its kind or remove it. Include Send.',
    emptyGraph: 'Add and connect at least one step before saving.',
    branchGraph: 'Only sequential steps are supported. Remove branches or merges.',
    cyclicGraph: 'The steps contain a cycle. Remove the loop.',
    disconnectedGraph: 'Connect every step into one complete sequence.',
    invalidGraph: 'A connection refers to an invalid step. Remove it and reconnect.',
    unknownStep: 'Unsupported step: {step}. Its original value is retained. Explicitly change or remove it before saving.',
    selectStep: 'Select a step on the canvas to edit it',
    stepKind: 'Step kind', removeStep: 'Remove selected step', loading: 'Loading pipeline',
    loadFailed: 'Could not load the pipeline', saveFailed: 'Could not save the pipeline',
    configuration: 'Existing retry and rate limit settings are saved with the steps.',
    invalidChannel: 'This channel is unsupported for pipelines. Select another channel.'
  } },
  ja: { pipelineEditor: {
    validGraph: '検証に成功しました',
    linearHint: '接続順に実行します。ステップをクリックまたはドラッグし、右端を次の左端に接続します。選択して種類の変更や削除ができます。送信は必須です。',
    emptyGraph: '保存する前にステップを追加して接続してください。', branchGraph: '順次実行のみ対応しています。分岐や合流を削除してください。',
    cyclicGraph: '循環があります。ループを削除してください。', disconnectedGraph: 'すべてのステップを一つの順序に接続してください。',
    invalidGraph: '無効なステップへの接続があります。削除して接続し直してください。', unknownStep: '未対応のステップ：{step}。元の値は保持されています。明示的に変更または削除してください。',
    selectStep: '編集するステップを選択', stepKind: 'ステップの種類', removeStep: '選択したステップを削除', loading: '読み込み中',
    loadFailed: '読み込めませんでした', saveFailed: '保存できませんでした', configuration: '既存の再試行と頻度制限の設定も保存します。', invalidChannel: '未対応のチャネルです。別のチャネルを選択してください。'
  } },
  de: { pipelineEditor: {
    validGraph: 'Validierung erfolgreich',
    linearHint: 'Schritte laufen in Verbindungsreihenfolge. Klicken oder ziehen Sie einen Schritt und verbinden Sie rechts mit links. Ausgewählte Schritte können geändert oder entfernt werden. Senden ist erforderlich.',
    emptyGraph: 'Fügen Sie vor dem Speichern Schritte hinzu und verbinden Sie diese.', branchGraph: 'Nur sequenzielle Schritte werden unterstützt. Entfernen Sie Verzweigungen und Zusammenführungen.',
    cyclicGraph: 'Entfernen Sie den Zyklus zwischen den Schritten.', disconnectedGraph: 'Verbinden Sie alle Schritte zu einer vollständigen Sequenz.',
    invalidGraph: 'Eine Verbindung verweist auf einen ungültigen Schritt. Erstellen Sie sie erneut.', unknownStep: 'Nicht unterstützter Schritt: {step}. Der Originalwert bleibt erhalten. Ändern oder entfernen Sie ihn ausdrücklich.',
    selectStep: 'Schritt zum Bearbeiten auswählen', stepKind: 'Schritttyp', removeStep: 'Ausgewählten Schritt entfernen', loading: 'Pipeline wird geladen',
    loadFailed: 'Pipeline konnte nicht geladen werden', saveFailed: 'Pipeline konnte nicht gespeichert werden', configuration: 'Bestehende Wiederholungs- und Ratenlimits werden mitgespeichert.', invalidChannel: 'Dieser Kanal wird nicht unterstützt. Wählen Sie einen anderen.'
  } },
  ru: { pipelineEditor: {
    validGraph: 'Проверка пройдена',
    linearHint: 'Шаги выполняются по порядку связей. Добавьте шаг нажатием или перетаскиванием и соедините правый порт с левым. Выбранный шаг можно изменить или удалить. Отправка обязательна.',
    emptyGraph: 'Добавьте и соедините шаги перед сохранением.', branchGraph: 'Поддерживается только последовательность. Удалите ветвления и слияния.',
    cyclicGraph: 'Удалите цикл между шагами.', disconnectedGraph: 'Соедините все шаги в одну последовательность.',
    invalidGraph: 'Связь указывает на недопустимый шаг. Создайте её заново.', unknownStep: 'Неподдерживаемый шаг: {step}. Исходное значение сохранено. Явно измените или удалите его.',
    selectStep: 'Выберите шаг для редактирования', stepKind: 'Тип шага', removeStep: 'Удалить выбранный шаг', loading: 'Загрузка процесса',
    loadFailed: 'Не удалось загрузить процесс', saveFailed: 'Не удалось сохранить процесс', configuration: 'Настройки повторов и ограничения частоты также сохраняются.', invalidChannel: 'Канал не поддерживается. Выберите другой.'
  } },
  pt: { pipelineEditor: {
    validGraph: 'Validação concluída',
    linearHint: 'As etapas seguem a ordem das conexões. Clique ou arraste uma etapa e conecte a saída direita à entrada esquerda. Selecione para alterar ou remover. Inclua o envio.',
    emptyGraph: 'Adicione e conecte etapas antes de salvar.', branchGraph: 'Somente etapas sequenciais são aceitas. Remova ramificações ou junções.',
    cyclicGraph: 'Remova o ciclo entre as etapas.', disconnectedGraph: 'Conecte todas as etapas em uma sequência completa.',
    invalidGraph: 'Uma conexão aponta para uma etapa inválida. Reconecte-a.', unknownStep: 'Etapa não aceita: {step}. O valor original foi mantido. Altere ou remova explicitamente.',
    selectStep: 'Selecione uma etapa para editar', stepKind: 'Tipo de etapa', removeStep: 'Remover etapa selecionada', loading: 'Carregando fluxo',
    loadFailed: 'Não foi possível carregar', saveFailed: 'Não foi possível salvar', configuration: 'As configurações existentes de repetição e limites também serão salvas.', invalidChannel: 'Canal não aceito. Selecione outro.'
  } },
  fr: { pipelineEditor: {
    validGraph: 'Validation réussie',
    linearHint: 'Les étapes suivent les connexions. Cliquez ou glissez une étape, puis reliez le port droit au port gauche suivant. Sélectionnez une étape pour la modifier ou la supprimer. Incluez un envoi.',
    emptyGraph: 'Ajoutez et reliez des étapes avant de sauvegarder.', branchGraph: 'Seules les étapes séquentielles sont prises en charge. Supprimez les branches et les fusions.',
    cyclicGraph: 'Supprimez le cycle entre les étapes.', disconnectedGraph: 'Reliez toutes les étapes en une séquence complète.',
    invalidGraph: 'Une connexion cible une étape invalide. Recréez la connexion.', unknownStep: 'Étape non prise en charge : {step}. La valeur originale est conservée. Modifiez-la ou supprimez-la explicitement.',
    selectStep: 'Sélectionnez une étape à modifier', stepKind: 'Type d’étape', removeStep: 'Supprimer l’étape sélectionnée', loading: 'Chargement du parcours',
    loadFailed: 'Chargement impossible', saveFailed: 'Sauvegarde impossible', configuration: 'Les réglages existants de relance et de limitation seront également sauvegardés.', invalidChannel: 'Canal non pris en charge. Choisissez-en un autre.'
  } },
  es: { pipelineEditor: {
    validGraph: 'Validación correcta',
    linearHint: 'Los pasos siguen el orden de las conexiones. Pulse o arrastre un paso y conecte su puerto derecho al izquierdo siguiente. Seleccione para cambiar o eliminar. Incluya un envío.',
    emptyGraph: 'Añada y conecte pasos antes de guardar.', branchGraph: 'Solo se admiten pasos secuenciales. Elimine ramas o uniones.',
    cyclicGraph: 'Elimine el ciclo entre los pasos.', disconnectedGraph: 'Conecte todos los pasos en una secuencia completa.',
    invalidGraph: 'Una conexión apunta a un paso no válido. Vuelva a conectarlo.', unknownStep: 'Paso no admitido: {step}. Se conserva el valor original. Cámbielo o elimínelo explícitamente.',
    selectStep: 'Seleccione un paso para editar', stepKind: 'Tipo de paso', removeStep: 'Eliminar paso seleccionado', loading: 'Cargando flujo',
    loadFailed: 'No se pudo cargar', saveFailed: 'No se pudo guardar', configuration: 'También se guardarán los ajustes existentes de reintentos y límites.', invalidChannel: 'Canal no admitido. Seleccione otro.'
  } },
  ar: { pipelineEditor: {
    validGraph: 'نجح التحقق',
    linearHint: 'تُنفذ الخطوات حسب ترتيب الروابط. انقر أو اسحب خطوة ثم صِل المنفذ الأيمن بالأيسر التالي. حدد خطوة لتغييرها أو حذفها. خطوة الإرسال مطلوبة.',
    emptyGraph: 'أضف خطوات واربطها قبل الحفظ.', branchGraph: 'الخطوات المتسلسلة فقط مدعومة. أزل التفرعات والدمج.',
    cyclicGraph: 'أزل الدورة بين الخطوات.', disconnectedGraph: 'اربط جميع الخطوات في تسلسل كامل.',
    invalidGraph: 'يشير رابط إلى خطوة غير صالحة. أعد إنشاء الرابط.', unknownStep: 'خطوة غير مدعومة: {step}. تم الاحتفاظ بالقيمة الأصلية. غيّرها أو أزلها صراحةً.',
    selectStep: 'حدد خطوة لتحريرها', stepKind: 'نوع الخطوة', removeStep: 'إزالة الخطوة المحددة', loading: 'جارٍ تحميل المسار',
    loadFailed: 'تعذر التحميل', saveFailed: 'تعذر الحفظ', configuration: 'تُحفظ إعدادات إعادة المحاولة والحدود الحالية مع الخطوات.', invalidChannel: 'قناة غير مدعومة. حدد قناة أخرى.'
  } }
}
