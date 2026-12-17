package curation

import "time"

// PostTemplate captures the reusable structural skeleton of a high-performing
// social post (hook pattern, section/slide order, pacing, tone, CTA) stripped
// of its original topic facts so it can be applied to any new topic.
type PostTemplate struct {
	ID          string    `json:"id"`
	WorkspaceID int64     `json:"workspace_id,omitempty"`
	Name        string    `json:"name"`
	Platform    string    `json:"platform"` // "X", "小红书", "公众号"
	Format      string    `json:"format"`   // "post", "article"
	HookPattern string    `json:"hook_pattern"`
	Structure   []string  `json:"structure"`
	Tone        string    `json:"tone,omitempty"`
	Pacing      string    `json:"pacing,omitempty"`
	CTA         string    `json:"cta,omitempty"`
	Avoid       string    `json:"avoid,omitempty"`
	SourceTitle string    `json:"source_title,omitempty"`
	SourceURL   string    `json:"source_url,omitempty"`
	Builtin     bool      `json:"builtin,omitempty"`
	CreatedAt   time.Time `json:"created_at,omitempty"`
}

// BuiltinTemplates returns the curated starter skeletons for X, Xiaohongshu,
// and WeChat Official Accounts.
func BuiltinTemplates() []PostTemplate {
	return []PostTemplate{
		{
			ID:          "builtin:x-contrarian",
			Name:        "反常识单帖",
			Platform:    "X",
			Format:      "post",
			HookPattern: "用一句话打破直觉/指出常见误区，直接亮结论（不超过 30 字）",
			Structure: []string{
				"第 1 句：反常识结论或痛点钩子",
				"中间：2-3 条极简要点（用短横线列表，每条不超过 18 字）",
				"结尾：1 句判断 + 自然署名原作者（via @handle）或轻提问",
			},
			Tone:    "crisp",
			Pacing:  "总字数严格 ≤140 汉字，2-3 处空行留呼吸感",
			CTA:     "可选轻提问，不强求点赞转发",
			Avoid:   "不要用“今日热点：”“本文介绍”，最多 0-1 个标签",
			Builtin: true,
		},
		{
			ID:          "builtin:x-thread-breakdown",
			Name:        "工具/干货拆解线程",
			Platform:    "X",
			Format:      "article",
			HookPattern: "1/ 抛痛点或惊人结果 + 说明往下看能拿到什么（如“整理了 N 条核心规矩”）",
			Structure: []string{
				"1/ 强钩子 + 总览（告诉读者为什么值得往下划）",
				"2/ 问题根因：为什么大多数人以前做不好",
				"3/ 核心要点 1（1 条只讲 1 件事，配具体细节或参数）",
				"4/ 核心要点 2",
				"5/ 核心要点 3（按内容可延展到 6/-7/）",
				"末条/ 一句收尾总结 + 原作者署名/原文链接 + 轻互动问题",
			},
			Tone:    "crisp",
			Pacing:  "共 5-8 条，每条严格 ≤130 汉字，条间空行",
			CTA:     "末条自然抛一个与读者经验相关的小问题",
			Avoid:   "不要把 3 个要点塞进同一条推文，不要每条都加标签",
			Builtin: true,
		},
		{
			ID:          "builtin:xhs-checklist",
			Name:        "清单/避坑图文",
			Platform:    "小红书",
			Format:      "post",
			HookPattern: "标题 ≤20 字（痛点+数字）；开头 1-2 句直击读者常见踩坑场景",
			Structure: []string{
				"P1 封面：吸睛主标题 + 1 句副标题承诺（解决什么痛点）",
				"P2 共鸣引入：1-2 句说出大家常遇到的问题及背后真正原因",
				"P3-P6 编号干货：3-5 条可执行清单，每页/每条「短小标题 + 1-2 句大白话」",
				"尾页 落地建议：怎么立刻用起来 + 1 句互动结尾 + 3-5 个 #标签",
			},
			Tone:    "friendly",
			Pacing:  "350-700 字（≤900 字），手机端短句多空行，每段 1-3 句",
			CTA:     "引导收藏备用或在评论区分享踩坑经历",
			Avoid:   "不要“家人们谁懂啊”油腻腔，不要满屏感叹号",
			Builtin: true,
		},
		{
			ID:          "builtin:xhs-tutorial",
			Name:        "实操教程卡片",
			Platform:    "小红书",
			Format:      "article",
			HookPattern: "标题突出“从 0 到 1 / 具体成果 / 时间成本”；P1 直接给出最终效果承诺",
			Structure: []string{
				"P1 封面：明确结果 + 目标人群（谁适合看）",
				"P2 准备清单：需要的工具/前提条件（2-4 项）",
				"P3 Step 1：第一步具体动作 + 关键注意点",
				"P4 Step 2：第二步具体动作 + 常见坑位",
				"P5 Step 3：第三步验证/出效果",
				"尾页 总结：适用边界 + 收藏提示 + 3-5 个 #标签",
			},
			Tone:    "friendly",
			Pacing:  "600-900 字，每页只讲 1 个步骤，留白充足便于做图",
			CTA:     "收藏防走丢，评论区问具体卡点",
			Avoid:   "不要跳步骤，不要把所有步骤挤在同一页",
			Builtin: true,
		},
		{
			ID:          "builtin:wechat-sharp-take",
			Name:        "热点锐评短文",
			Platform:    "公众号",
			Format:      "post",
			HookPattern: "18-28 字有判断力的标题；导语 80-120 字从一个具体细节切入直接亮观点",
			Structure: []string{
				"导语：1 个具体现象/数字 + 今天的核心判断",
				"## 到底发生了什么（客观压缩事实，不流水账）",
				"## 为什么这件事值得注意（拆出 1-2 个底层变化或反常识点）",
				"## 对我们的直接影响（具体可执行启发或边界提醒）",
				"结尾：1-2 句克制收尾 + 自然来源署名",
			},
			Tone:    "sharp",
			Pacing:  "700-1000 字，每段 2-4 句（≤120 字），适合手机阅读",
			CTA:     "留一个值得思考的结尾判断，不强行求三连",
			Avoid:   "不要新闻通稿腔，不要用“综上所述”“未来可期”",
			Builtin: true,
		},
		{
			ID:          "builtin:wechat-deep-dive",
			Name:        "方法/架构深度拆解",
			Platform:    "公众号",
			Format:      "article",
			HookPattern: "信息密度高的克制标题；导语从读者熟悉的老难题引出完整解法",
			Structure: []string{
				"导语：100-150 字，提出核心问题与文章能带走的收获",
				"## 一、为什么传统做法总是翻车（拆解本质原因）",
				"## 二、核心方法/规则完整拆解（把每条具体原则、参数、步骤讲透）",
				"## 三、真实案例与落地方式（具体工具组合与细节）",
				"## 四、局限与使用建议（客观交代边界与适用前提）",
				"结尾：简短收束 + 参考原文链接",
			},
			Tone:    "crisp",
			Pacing:  "1200-1800 字，短段落 + ## 小标题 + 关键处加粗/引用块",
			CTA:     "结尾邀请读者分享自己的实践经验",
			Avoid:   "不要泛泛而谈用“等”字略过干货，不要大段无空行文字墙",
			Builtin: true,
		},
	}
}
