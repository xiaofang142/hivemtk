package service

import "strings"

var customerGroupTagRules = []struct {
	tag      string
	keywords []string
}{
	{"群:交友", []string{"交友", "相亲", "脱单", "催婚", "征婚", "单身", "缘分", "情侣", "找对象"}},
	{"群:二手闲置", []string{"闲置", "二手", "转让", "求购", "回收", "中转"}},
	{"群:运动户外", []string{"钓鱼", "露营", "徒步", "登山", "骑行", "运动", "健身", "跑步", "野钓", "路亚", "自驾", "户外"}},
	{"群:亲子", []string{"亲子", "宝妈", "育儿", "遛娃", "母婴", "家教", "母子"}},
	{"群:本地生活", []string{"合租", "租房", "招聘", "求职", "兼职", "外卖", "探店", "酒吧", "医美"}},
	{"群:娱乐社交", []string{"牌局", "麻将", "喝酒", "开黑", "游戏", "剧本杀", "桌游", "ktv"}},
	{"群:宠物", []string{"宠物", "领养"}},
	{"群:技术交流", []string{"技术", "开发", "开源", "编程", "hivemtk", "uniapp", "电商", "运营", "资源"}},
}

// inboundGroupContextTags 从群名提炼可核对的群属性标签。
//
// 群名是公开且对全群成员一致的语境（「成都金牛区小麻将搭子群」对每个成员都成立），
// 因此可以安全地作为这些成员共有的标签；它不推断任何个人信息。个人专属标签仍由
// 各自的会话画像产生。返回的标签带「群:」前缀，和画像结论在列表里可区分。
func inboundGroupContextTags(groupName string) []string {
	name := strings.ToLower(strings.TrimSpace(groupName))
	if name == "" {
		return nil
	}
	tags := make([]string, 0, 2)
	seen := make(map[string]struct{}, 2)
	for _, rule := range customerGroupTagRules {
		for _, keyword := range rule.keywords {
			if !strings.Contains(name, keyword) {
				continue
			}
			if _, ok := seen[rule.tag]; ok {
				break
			}
			seen[rule.tag] = struct{}{}
			tags = append(tags, rule.tag)
			break
		}
		if len(tags) >= 2 {
			break
		}
	}
	return tags
}
