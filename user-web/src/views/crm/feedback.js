function feedback(objectRequired, arrayRequired, unavailable, scanScope, exportScope) {
  return {
    crmFeedback: {
      objectRequired: () => objectRequired,
      arrayRequired: () => arrayRequired,
      unavailable: () => unavailable,
      scanScope: () => scanScope,
      exportScope: () => exportScope,
    },
  }
}

export const crmFeedback = {
  zh: feedback('请输入 JSON 对象', '请输入 JSON 数组', '数据暂不可用', '目前仅支持扫描客户，请清空实体范围。', '目前仅支持导出客户的全部字段，支持按关键词、行业和负责人筛选，格式为 JSON 或 CSV。'),
  en: feedback('Enter a JSON object', 'Enter a JSON array', 'Data unavailable', 'Only customers can be scanned. Clear the entity selection.', 'Only full customer records in JSON or CSV are supported. Filter by keyword, industry or owner.'),
  ja: feedback('JSON オブジェクトを入力してください', 'JSON 配列を入力してください', 'データを取得できません', '顧客のみスキャンできます。エンティティの選択を解除してください。', '顧客の全項目のみ JSON または CSV で出力できます。キーワード、業種、担当者で絞り込めます。'),
  ar: feedback('أدخل كائن JSON', 'أدخل مصفوفة JSON', 'البيانات غير متاحة', 'الفحص متاح للعملاء فقط. امسح اختيار الكيانات.', 'يمكن تصدير جميع حقول العملاء فقط بتنسيق JSON أو CSV، مع التصفية بالكلمة أو القطاع أو المسؤول.'),
  es: feedback('Introduce un objeto JSON', 'Introduce un arreglo JSON', 'Datos no disponibles', 'Solo se pueden analizar clientes. Borra la selección de entidades.', 'Solo se exportan todos los campos de clientes en JSON o CSV. Filtra por palabra clave, sector o responsable.'),
  fr: feedback('Saisissez un objet JSON', 'Saisissez un tableau JSON', 'Données indisponibles', 'Seuls les clients peuvent être analysés. Effacez la sélection des entités.', 'Seuls les clients avec tous leurs champs sont exportables en JSON ou CSV. Filtres possibles par mot-clé, secteur ou responsable.'),
  de: feedback('JSON-Objekt eingeben', 'JSON-Array eingeben', 'Daten nicht verfügbar', 'Nur Kunden können geprüft werden. Entfernen Sie die Entitätsauswahl.', 'Nur vollständige Kundendaten in JSON oder CSV sind verfügbar. Filter nach Stichwort, Branche oder zuständiger Person sind möglich.'),
  ru: feedback('Введите объект JSON', 'Введите массив JSON', 'Данные недоступны', 'Проверка доступна только для клиентов. Очистите выбор сущностей.', 'Доступен экспорт всех полей клиентов в JSON или CSV. Фильтры по ключевому слову, отрасли и ответственному.'),
  pt: feedback('Insira um objeto JSON', 'Insira um array JSON', 'Dados indisponíveis', 'Só é possível analisar clientes. Limpe a seleção de entidades.', 'Só é possível exportar todos os campos dos clientes em JSON ou CSV. Filtre por palavra-chave, setor ou responsável.'),
}
