// SOV 自有品牌判定工具（纯函数，便于单测）。
//
// 口径：后端 getSOV / getSOVTrend 返回行自带的 is_own 是**唯一权威**，
// 由后端按租户品牌（brand_name）判定。前端不再按品牌名（如 hivemtk）
// 猜测自有品牌——那会把白标租户的自有品牌误判为竞品。

/**
 * 映射后端 SOV 行为前端行，原样保留后端 is_own。
 * 老版本响应没有 is_own 时安全降级为 false：不误判任何品牌为自有。
 * @param {Array} list 后端返回的品牌 SOV 列表（或包含 list/data 的响应体）
 * @returns {Array} 映射后的行
 */
export function mapSovRows(list) {
  const rows = Array.isArray(list) ? list : (list?.list || list?.data || [])
  return rows.map((r) => ({
    brand: r.brand || '未知',
    mentions: Number(r.mentions || 0),
    total_mentions_all_brands: Number(r.total_mentions_all_brands || 0),
    sov_percent: Number(r.sov_percent || 0),
    avg_sentiment: r.avg_sentiment || 'neutral',
    is_own: r.is_own === true
  }))
}

/**
 * 自有品牌名：取 is_own=true 的行；未识别时返回空串（不再回退 'HiveMTK'）。
 * @param {Array} rows 已由 mapSovRows 映射的行
 * @returns {string}
 */
export function ownBrandFromRows(rows) {
  return rows.find((r) => r.is_own)?.brand || ''
}

/**
 * 上一窗口自有品牌基准行：优先用响应行的 is_own；
 * 兼容老响应无 is_own 时按当前自有品牌名精确匹配。
 * @param {Array} prev 上一窗口品牌 SOV 列表
 * @param {string} ownBrand 当前自有品牌名
 * @returns {object|undefined}
 */
export function findPrevOwnEntry(prev, ownBrand) {
  const list = Array.isArray(prev) ? prev : []
  return list.find((e) => e.is_own === true || (ownBrand && e.brand === ownBrand))
}
