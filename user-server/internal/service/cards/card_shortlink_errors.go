package cards

import "errors"

var ErrCardRedirectURLRequired = errors.New("卡片未配置跳转地址（redirect_url），无法生成短链")
