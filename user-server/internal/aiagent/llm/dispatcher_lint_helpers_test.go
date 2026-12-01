package llm

// pickEnabledFallback 保留既有签名（同包测试按它断言质量排序）。
func (d *Dispatcher) pickEnabledFallback(route *ScenarioRoute) string {
	if names := d.fallbackCandidates(route); len(names) > 0 {
		return names[0]
	}
	return ""
}
