package service

import (
	"encoding/json"

	"hivemtk-user/internal/model"
)

func GetCustomerEventData(e *model.CustomerEvent) map[string]any {
	if e == nil || e.EventData == "" {
		return map[string]any{}
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(e.EventData), &data); err != nil {
		return map[string]any{}
	}
	return data
}

func SetCustomerEventData(e *model.CustomerEvent, data map[string]any) error {
	if e == nil {
		return nil
	}
	if data == nil {
		data = map[string]any{}
	}
	jsonData, err := json.Marshal(data)
	if err != nil {
		return err
	}
	e.EventData = string(jsonData)
	return nil
}
