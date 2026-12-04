package service

import (
	"encoding/json"
	"time"

	"hivemtk-user/internal/model"
)

func toJSONArray(data []byte) model.JSONArray {
	if len(data) == 0 {
		return model.JSONArray{}
	}
	var arr []any
	if err := json.Unmarshal(data, &arr); err != nil {
		return model.JSONArray{}
	}
	return model.JSONArray(arr)
}

var cstZone = time.FixedZone("CST", 8*3600)

func cstLoc() *time.Location {
	return time.FixedZone("CST", 8*3600)
}
