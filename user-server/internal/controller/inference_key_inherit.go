package controller

import "strings"

type inferenceEndpointAccount struct {
	baseURL string
	model   string
	apiKey  string
}

func sameInferenceEndpoint(aBaseURL, aModel, bBaseURL, bModel string) bool {
	return strings.TrimSpace(aBaseURL) == strings.TrimSpace(bBaseURL) &&
		strings.TrimSpace(aModel) == strings.TrimSpace(bModel)
}

func inheritTopLevelInferenceKey(requestedKey, requestedBaseURL, requestedModel, currentBaseURL, currentModel, currentKey string) string {
	if strings.TrimSpace(requestedKey) != "" {
		return requestedKey
	}
	if strings.TrimSpace(currentKey) == "" {
		return ""
	}
	if strings.TrimSpace(requestedBaseURL) == "" && strings.TrimSpace(requestedModel) == "" {
		return currentKey
	}
	if sameInferenceEndpoint(requestedBaseURL, requestedModel, currentBaseURL, currentModel) {
		return currentKey
	}
	return ""
}

func preserveInferenceAccountKeys(baseURLs, models, requestedKeys []string, oldAccounts []inferenceEndpointAccount) []string {
	keys := make([]string, len(requestedKeys))
	used := make([]bool, len(oldAccounts))
	for i := range requestedKeys {
		if strings.TrimSpace(requestedKeys[i]) != "" {
			keys[i] = requestedKeys[i]
			continue
		}
		if i < len(oldAccounts) && !used[i] && strings.TrimSpace(oldAccounts[i].apiKey) != "" && sameInferenceEndpoint(baseURLs[i], models[i], oldAccounts[i].baseURL, oldAccounts[i].model) {
			keys[i] = oldAccounts[i].apiKey
			used[i] = true
			continue
		}
		for j := range oldAccounts {
			if used[j] || strings.TrimSpace(oldAccounts[j].apiKey) == "" {
				continue
			}
			if sameInferenceEndpoint(baseURLs[i], models[i], oldAccounts[j].baseURL, oldAccounts[j].model) {
				keys[i] = oldAccounts[j].apiKey
				used[j] = true
				break
			}
		}
	}
	return keys
}
