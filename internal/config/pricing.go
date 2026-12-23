package config

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// DefaultCurrency 是价格表未填写币种时使用的货币。
const DefaultCurrency = "CNY"

// DefaultPriceUnit 是价格表未填写计价单位时使用的 token 数量：每百万 token。
const DefaultPriceUnit int64 = 1_000_000

// PricePeriod 是规则生效的一个本地时间段（HH:MM）。
// End 早于 Start 表示跨天，例如 22:00 到 06:00。
//
// Days 限定生效的星期（1=周一 ... 7=周日），空表示每天生效。
// 工作日高峰可写成 [1,2,3,4,5]。
type PricePeriod struct {
	Start string `json:"start"`
	End   string `json:"end"`
	Days  []int  `json:"days,omitempty"`
}

// PriceRule 是一条定价规则，单价单位为「每 unit 个 token 的货币金额」。
//
// Provider / Model 支持 "*" 通配，留空同样视为通配。
// 规则按配置顺序匹配，第一条命中为准，因此把精确规则写在前面、
// 通配规则写在后面即可。
//
// Windows 是该规则生效的本地时间段列表，空列表表示全天生效。
// 一条规则可以配置多个时段（例如空闲时段分成早晚两段），
// 只要调用时间落在任意一段内即命中。
//
// Start / End 是旧版的单时段写法，仍兼容；与 Windows 不能同时配置。
//
// CacheWrite 省略时按 Output 单价计费，用于没有单独缓存写价格的模型；
// 显式写 0 表示缓存写免费。
type PriceRule struct {
	// Name 是计费规则名称。模型通过 models.<name>.pricing 引用该名称，
	// 同名规则可以按不同时段配置多条，按顺序匹配。
	// 未填写名称的旧规则仍按 Provider / Model 匹配。
	Name     string        `json:"name,omitempty"`
	Provider string        `json:"provider,omitempty"`
	Model    string        `json:"model,omitempty"`
	Start    string        `json:"start,omitempty"`
	End      string        `json:"end,omitempty"`
	Windows  []PricePeriod `json:"windows,omitempty"`
	// Currency / Unit / Holidays 是规则级配置；留空时分别继承 pricing 顶层的
	// 同名字段，兼容旧版配置。Holidays 写空数组表示该规则没有节假日。
	Currency   string   `json:"currency,omitempty"`
	Unit       int64    `json:"unit,omitempty"`
	Holidays   []string `json:"holidays,omitempty"`
	Input      float64  `json:"input,omitempty"`
	Output     float64  `json:"output,omitempty"`
	CacheRead  float64  `json:"cache_read,omitempty"`
	CacheWrite *float64 `json:"cache_write,omitempty"`

	// 下面两项在校验时预先解析，避免聚合时对每条记录重复解析时间。
	periods     []parsedPeriod
	windowReady bool
	// holidaySet 是该规则生效的节假日集合；holidayReady 表示已预解析。
	holidaySet   map[string]bool
	holidayReady bool
}

// parsedPeriod 是解析后的分钟数区间与星期集合。
type parsedPeriod struct {
	startMin int
	endMin   int
	// days 是星期位掩码：bit1=周一 ... bit7=周日；0 表示每天。
	days uint8
}

// matches 判断分钟数与星期是否落在该时段内。
func (p parsedPeriod) matches(minutes, weekday int) bool {
	if p.days != 0 && p.days&(1<<weekday) == 0 {
		return false
	}
	return inDailyWindow(p.startMin, p.endMin, minutes)
}

// CacheWritePrice 返回缓存写单价；未单独配置时沿用输出单价。
func (r *PriceRule) CacheWritePrice() float64 {
	if r.CacheWrite != nil {
		return *r.CacheWrite
	}
	return r.Output
}

// Pricing 是调用费用估算使用的价格表。
//
// 只做「按 token 用量 × 单价」的预估，不处理阶梯价、最低消费与汇率换算：
// 跨币种的厂商请自行换算成同一种货币后再填写。
type Pricing struct {
	Currency string `json:"currency,omitempty"`
	// Unit 是单价对应的 token 数量，例如 1000 表示每千 token、1000000 表示每百万 token。
	// 省略或为 0 时按每百万 token 计算。
	Unit int64 `json:"unit,omitempty"`
	// Holidays 是法定节假日日期（2006-01-02），这些日期只匹配不限定时间段的规则，
	// 用于让工作日高峰规则在节假日自动回落到空闲价格。
	Holidays []string    `json:"holidays,omitempty"`
	Rules    []PriceRule `json:"rules,omitempty"`
}

// TokenUnit 返回每份单价对应的 token 数量；未配置时为 100 万。
func (p *Pricing) TokenUnit() int64 {
	if p == nil || p.Unit <= 0 {
		return DefaultPriceUnit
	}
	return p.Unit
}

// CurrencyLabel 返回展示用的币种；未配置时为 CNY。
func (p *Pricing) CurrencyLabel() string {
	if p == nil {
		return DefaultCurrency
	}
	if c := strings.TrimSpace(p.Currency); c != "" {
		return c
	}
	return DefaultCurrency
}

// Match 按规则顺序查找第一条命中的价格，使用当前本地时间判断生效时段。
func (p *Pricing) Match(provider, model string) (PriceRule, bool) {
	return p.MatchAt(provider, model, time.Now())
}

// MatchAt 按规则顺序查找第一条命中的价格。
//
// 只有厂商、模型匹配且调用时间落在规则生效时段内才算命中；
// 没写时段的规则视为全天生效。法定节假日只匹配全天规则，
// 让工作日高峰规则自动回落到空闲价格。
func (p *Pricing) MatchAt(provider, model string, at time.Time) (PriceRule, bool) {
	if p == nil {
		return PriceRule{}, false
	}
	provider = strings.TrimSpace(provider)
	model = strings.TrimSpace(model)
	local := at.In(time.Local)
	minutes := local.Hour()*60 + local.Minute()
	weekday := isoWeekday(local)
	day := local.Format("2006-01-02")
	for i := range p.Rules {
		r := &p.Rules[i]
		// 具名规则只能通过模型绑定的规则名称命中，不参与旧版厂商 + 模型匹配。
		if strings.TrimSpace(r.Name) != "" {
			continue
		}
		if !matchPriceName(r.Provider, provider) {
			continue
		}
		if !matchPriceName(r.Model, model) {
			continue
		}
		if r.matchesAt(p, day, minutes, weekday) {
			return *r, true
		}
	}
	return PriceRule{}, false
}

// RuleNames 返回所有具名计费规则的名称（去重、排序）。
func (p *Pricing) RuleNames() []string {
	if p == nil {
		return nil
	}
	seen := make(map[string]string, len(p.Rules))
	for i := range p.Rules {
		name := strings.TrimSpace(p.Rules[i].Name)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if _, ok := seen[key]; !ok {
			seen[key] = name
		}
	}
	names := make([]string, 0, len(seen))
	for _, name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// HasRule 判断是否存在指定名称的计费规则（名称不区分大小写）。
func (p *Pricing) HasRule(name string) bool {
	_, ok := p.canonicalRuleName(name)
	return ok
}

// canonicalRuleName 返回规则名称在配置里的原始写法。
func (p *Pricing) canonicalRuleName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if p == nil || name == "" {
		return "", false
	}
	for i := range p.Rules {
		if strings.EqualFold(strings.TrimSpace(p.Rules[i].Name), name) {
			return strings.TrimSpace(p.Rules[i].Name), true
		}
	}
	return "", false
}

// MatchNamedAt 按规则名称与时间查找第一条命中的价格。
func (p *Pricing) MatchNamedAt(name string, at time.Time) (PriceRule, bool) {
	name = strings.TrimSpace(name)
	if p == nil || name == "" {
		return PriceRule{}, false
	}
	local := at.In(time.Local)
	minutes := local.Hour()*60 + local.Minute()
	weekday := isoWeekday(local)
	day := local.Format("2006-01-02")
	for i := range p.Rules {
		r := &p.Rules[i]
		if !strings.EqualFold(strings.TrimSpace(r.Name), name) {
			continue
		}
		if r.matchesAt(p, day, minutes, weekday) {
			return *r, true
		}
	}
	return PriceRule{}, false
}

// matchesAt 判断规则在指定日期与时间是否生效。
func (r *PriceRule) matchesAt(p *Pricing, day string, minutes, weekday int) bool {
	if r.isHoliday(p, day) {
		if _, constrained := r.effectivePeriods(); constrained {
			return false
		}
	}
	return r.matchesTime(minutes, weekday)
}

// effectiveCurrency 返回规则使用的币种：规则级优先，其次顶层默认。
func (r *PriceRule) effectiveCurrency(p *Pricing) string {
	if c := strings.TrimSpace(r.Currency); c != "" {
		return c
	}
	return p.CurrencyLabel()
}

// effectiveUnit 返回规则使用的计价单位：规则级优先，其次顶层默认。
func (r *PriceRule) effectiveUnit(p *Pricing) int64 {
	if r.Unit > 0 {
		return r.Unit
	}
	return p.TokenUnit()
}

// isHoliday 判断日期是否在该规则的节假日集合中。
// 规则未配置 holidays（nil）时继承顶层列表；显式空数组表示没有节假日。
func (r *PriceRule) isHoliday(p *Pricing, day string) bool {
	if r.holidayReady {
		return r.holidaySet[day]
	}
	holidays := r.Holidays
	if holidays == nil && p != nil {
		holidays = p.Holidays
	}
	for _, h := range holidays {
		if strings.TrimSpace(h) == day {
			return true
		}
	}
	return false
}

// isoWeekday 返回 1=周一 ... 7=周日。
func isoWeekday(t time.Time) int {
	wd := int(t.Weekday())
	if wd == 0 {
		return 7
	}
	return wd
}

// matchesTime 判断分钟数与星期是否落在规则的任意一个生效时段内。
//
// 校验过的规则使用预解析结果；尚未校验的价格表（测试或手工构造）
// 退化为现场解析。规则写了时段但都无法解析时不命中，避免把
// 限定规则误当成全天规则。
func (r *PriceRule) matchesTime(minutes, weekday int) bool {
	periods, constrained := r.effectivePeriods()
	if !constrained {
		return true
	}
	for _, p := range periods {
		if p.matches(minutes, weekday) {
			return true
		}
	}
	return false
}

// effectivePeriods 返回解析后的时段列表，以及规则是否配置了时段。
// 未校验的规则会兼容旧版 Start / End。
func (r *PriceRule) effectivePeriods() ([]parsedPeriod, bool) {
	if r.windowReady {
		return r.periods, len(r.periods) > 0
	}
	raw := r.Windows
	if len(raw) == 0 && (strings.TrimSpace(r.Start) != "" || strings.TrimSpace(r.End) != "") {
		raw = []PricePeriod{{Start: r.Start, End: r.End}}
	}
	if len(raw) == 0 {
		return nil, false
	}
	out := make([]parsedPeriod, 0, len(raw))
	for _, w := range raw {
		start, end := strings.TrimSpace(w.Start), strings.TrimSpace(w.End)
		if start == "" || end == "" {
			continue
		}
		s, err1 := parseClock(start)
		e, err2 := parseClock(end)
		if err1 != nil || err2 != nil || s == e {
			continue
		}
		days, _ := weekdayMask(w.Days)
		out = append(out, parsedPeriod{startMin: s, endMin: e, days: days})
	}
	return out, true
}

// inDailyWindow 判断分钟数是否在 [start, end) 内；start > end 表示跨天。
func inDailyWindow(start, end, minutes int) bool {
	if start < end {
		return minutes >= start && minutes < end
	}
	return minutes >= start || minutes < end
}

// Cost 计算一次调用的预估费用。未命中任何规则时返回 false。
//
// 输入 token 已扣除缓存命中，四项互不重叠，直接分别乘对应单价即可。
func (p *Pricing) Cost(provider, model string, input, output, cacheRead, cacheWrite int64) (float64, bool) {
	return p.CostAt(time.Now(), provider, model, input, output, cacheRead, cacheWrite)
}

// CostAt 按调用发生时间计算预估费用。高峰 / 空闲时段的规则据此匹配。
func (p *Pricing) CostAt(at time.Time, provider, model string, input, output, cacheRead, cacheWrite int64) (float64, bool) {
	cost, _, ok := p.CostDetailAt(at, provider, model, input, output, cacheRead, cacheWrite)
	return cost, ok
}

// CostDetailAt 在费用之外一并返回命中规则的币种，供面板按规则展示。
func (p *Pricing) CostDetailAt(at time.Time, provider, model string, input, output, cacheRead, cacheWrite int64) (float64, string, bool) {
	return p.CostDetailForRuleAt(at, provider, model, "", input, output, cacheRead, cacheWrite)
}

// CostDetailForRuleAt 按模型绑定的计费规则名称计算费用。
//
// ruleName 为空时退回旧版按 provider + model 匹配；指定名称时只在该名称的
// 规则中按时间匹配，匹配不到视为未定价，不会误用其它规则。
func (p *Pricing) CostDetailForRuleAt(at time.Time, provider, model, ruleName string, input, output, cacheRead, cacheWrite int64) (float64, string, bool) {
	var (
		rule PriceRule
		ok   bool
	)
	if strings.TrimSpace(ruleName) != "" {
		rule, ok = p.MatchNamedAt(ruleName, at)
	} else {
		rule, ok = p.MatchAt(provider, model, at)
	}
	if !ok {
		return 0, "", false
	}
	total := float64(input)*rule.Input +
		float64(output)*rule.Output +
		float64(cacheRead)*rule.CacheRead +
		float64(cacheWrite)*rule.CacheWritePrice()
	cost := total / float64(rule.effectiveUnit(p))
	// 保留 6 位小数：避免浮点误差把 0.1 累加成 0.30000000000000004。
	return math.Round(cost*1e6) / 1e6, rule.effectiveCurrency(p), true
}

// ModelRouteForCall 返回调用记录对应的模型映射（按 provider + 上游模型匹配）。
// 未匹配到返回 nil。
func (c *Config) ModelRouteForCall(provider, model string) *ModelRoute {
	if c == nil || len(c.Models) == 0 {
		return nil
	}
	provider = strings.TrimSpace(provider)
	model = strings.TrimSpace(model)
	for _, name := range c.ModelNames() {
		route := c.Models[name]
		if route == nil {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(route.Provider), provider) {
			continue
		}
		if c.routeMatchesModel(route, name, model) {
			return route
		}
	}
	return nil
}

// ModelMultiplier 返回模型映射配置的计费倍率；未配置时为 1。
func (c *Config) ModelMultiplier(provider, model string) float64 {
	route := c.ModelRouteForCall(provider, model)
	if route == nil {
		return 1
	}
	return route.MultiplierValue()
}

// ModelPricingRule 返回调用记录应使用的计费规则名称。
//
// 遍历 models，找到与该调用（provider + 上游模型）对应的模型映射，
// 返回其 pricing 字段。未绑定计费规则的模型返回空字符串，
// 由规则自身的 provider / model 匹配决定（兼容旧配置）。
func (c *Config) ModelPricingRule(provider, model string) string {
	route := c.ModelRouteForCall(provider, model)
	if route == nil {
		return ""
	}
	ruleName := strings.TrimSpace(route.Pricing)
	if ruleName == "" {
		return ""
	}
	if canonical, ok := c.pricingRuleName(ruleName); ok {
		return canonical
	}
	return ruleName
}

// pricingRuleName 返回计费规则名称在价格表里的原始写法。
func (c *Config) pricingRuleName(name string) (string, bool) {
	if c == nil || c.Pricing == nil {
		return "", false
	}
	return c.Pricing.canonicalRuleName(name)
}

// routeMatchesModel 判断一条模型映射是否对应调用记录里的上游模型。
func (c *Config) routeMatchesModel(route *ModelRoute, clientName, model string) bool {
	routeModel := strings.TrimSpace(route.Model)
	if routeModel != "" {
		return strings.EqualFold(routeModel, model)
	}
	if strings.EqualFold(clientName, model) {
		return true
	}
	p := c.Providers[route.Provider]
	if p == nil {
		return false
	}
	if strings.TrimSpace(p.Model) != "" && strings.EqualFold(strings.TrimSpace(p.Model), model) {
		return true
	}
	hasEndpointModel := false
	for _, ep := range p.Protocols {
		if ep == nil || strings.TrimSpace(ep.Model) == "" {
			continue
		}
		hasEndpointModel = true
		if strings.EqualFold(strings.TrimSpace(ep.Model), model) {
			return true
		}
	}
	// 厂商与端点都没写模型时，上游收到的就是客户端模型名，按通配处理。
	return strings.TrimSpace(p.Model) == "" && !hasEndpointModel
}

// matchPriceName 判断一条规则名是否命中实际值。空值与 "*" 表示通配。
func matchPriceName(pattern, value string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" || pattern == "*" {
		return true
	}
	return strings.EqualFold(pattern, value)
}

// validatePricing 校验价格表：厂商必须存在，单价不能为负，同一键不能重复。
func (c *Config) validatePricing() error {
	p := c.Pricing
	if p == nil {
		return nil
	}
	p.Currency = strings.TrimSpace(p.Currency)
	if p.Currency == "" {
		p.Currency = DefaultCurrency
	}
	if p.Unit < 0 {
		return fmt.Errorf("配置错误: pricing.unit 不能为负数: %d（0 表示默认每百万 token）", p.Unit)
	}
	for i := range p.Holidays {
		h := strings.TrimSpace(p.Holidays[i])
		if h == "" {
			return fmt.Errorf("配置错误: pricing.holidays[%d] 不能为空", i)
		}
		if _, err := time.ParseInLocation("2006-01-02", h, time.Local); err != nil {
			return fmt.Errorf("配置错误: pricing.holidays[%d] 不是 2006-01-02 格式: %q", i, h)
		}
		p.Holidays[i] = h
	}

	seen := make(map[string]int, len(p.Rules))
	for i := range p.Rules {
		r := &p.Rules[i]
		r.Name = strings.TrimSpace(r.Name)
		r.Provider = strings.TrimSpace(r.Provider)
		r.Model = strings.TrimSpace(r.Model)
		r.Start = strings.TrimSpace(r.Start)
		r.End = strings.TrimSpace(r.End)
		label := fmt.Sprintf("pricing.rules[%d]", i)
		if r.Name != "" {
			label += "（" + r.Name + "）"
		}

		if r.Provider == "" {
			if r.Name == "" {
				return fmt.Errorf("配置错误: %s.provider 不能为空（具名规则可留空，匹配任意厂商请写 *）", label)
			}
		} else if r.Provider != "*" {
			if _, ok := c.Providers[r.Provider]; !ok {
				return fmt.Errorf("配置错误: %s.provider 引用了不存在的厂商 %q", label, r.Provider)
			}
		}

		prices := map[string]float64{
			"input":      r.Input,
			"output":     r.Output,
			"cache_read": r.CacheRead,
		}
		if r.CacheWrite != nil {
			prices["cache_write"] = *r.CacheWrite
		}
		for name, v := range prices {
			if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
				return fmt.Errorf("配置错误: %s.%s 不能为负数: %v", label, name, v)
			}
		}

		// 规则级币种、计价单位与节假日；留空时继承顶层默认。
		r.Currency = strings.TrimSpace(r.Currency)
		if r.Unit < 0 {
			return fmt.Errorf("配置错误: %s.unit 不能为负数: %d", label, r.Unit)
		}
		holidays := r.Holidays
		if holidays == nil {
			holidays = p.Holidays
		}
		holidaySet := make(map[string]bool, len(holidays))
		for j := range holidays {
			h := strings.TrimSpace(holidays[j])
			if h == "" {
				return fmt.Errorf("配置错误: %s.holidays[%d] 不能为空", label, j)
			}
			if _, err := time.ParseInLocation("2006-01-02", h, time.Local); err != nil {
				return fmt.Errorf("配置错误: %s.holidays[%d] 不是 2006-01-02 格式: %q", label, j, h)
			}
			holidays[j] = h
			holidaySet[h] = true
		}
		if r.Holidays != nil {
			r.Holidays = holidays
		}
		r.holidaySet = holidaySet
		r.holidayReady = true

		// 时段：新版用 windows 列表，旧版单时段 start/end 仍兼容，但不能混用。
		if len(r.Windows) > 0 && (r.Start != "" || r.End != "") {
			return fmt.Errorf("配置错误: %s 不能同时配置 windows 与旧版 start/end，请只保留 windows", label)
		}
		raw := r.Windows
		if len(raw) == 0 && (r.Start != "" || r.End != "") {
			if r.Start == "" || r.End == "" {
				return fmt.Errorf("配置错误: %s 的 start 与 end 需要同时配置（留空表示全天）", label)
			}
			raw = []PricePeriod{{Start: r.Start, End: r.End}}
		}
		periods := make([]parsedPeriod, 0, len(raw))
		for j := range raw {
			w := &raw[j]
			w.Start = strings.TrimSpace(w.Start)
			w.End = strings.TrimSpace(w.End)
			wlabel := fmt.Sprintf("%s.windows[%d]", label, j)
			if w.Start == "" || w.End == "" {
				return fmt.Errorf("配置错误: %s 的 start 与 end 需要同时配置", wlabel)
			}
			start, err := parseClock(w.Start)
			if err != nil {
				return fmt.Errorf("配置错误: %s 的 start 无效: %w", wlabel, err)
			}
			end, err := parseClock(w.End)
			if err != nil {
				return fmt.Errorf("配置错误: %s 的 end 无效: %w", wlabel, err)
			}
			if start == end {
				return fmt.Errorf("配置错误: %s 的 start 与 end 相同（%s），请检查", wlabel, w.Start)
			}
			days, err := weekdayMask(w.Days)
			if err != nil {
				return fmt.Errorf("配置错误: %s.%s", wlabel, err)
			}
			periods = append(periods, parsedPeriod{startMin: start, endMin: end, days: days})
		}
		r.periods = periods
		r.windowReady = true

		// 同一规则名（或同一厂商与模型）可以按不同时段配置多条规则，
		// 因此键里带上时段集合。
		var key string
		if r.Name != "" {
			key = "name:" + strings.ToLower(r.Name) + "|" + pricePeriodsKey(periods)
			if prev, ok := seen[key]; ok {
				return fmt.Errorf("配置错误: pricing.rules[%d] 与 pricing.rules[%d] 的计费规则名称与时段完全相同（%s / %s）",
					prev, i, r.Name, priceWindowsLabel(raw))
			}
		} else {
			key = "pm:" + strings.ToLower(r.Provider) + "|" + strings.ToLower(r.Model) + "|" + pricePeriodsKey(periods)
			if prev, ok := seen[key]; ok {
				return fmt.Errorf("配置错误: pricing.rules[%d] 与 pricing.rules[%d] 的厂商、模型与时段完全相同（%s / %s / %s）",
					prev, i, r.Provider, priceModelLabel(r.Model), priceWindowsLabel(raw))
			}
		}
		seen[key] = i
	}
	return nil
}

// pricePeriodsKey 生成与顺序无关的时段集合键，用于发现重复规则。
func pricePeriodsKey(periods []parsedPeriod) string {
	if len(periods) == 0 {
		return "all"
	}
	parts := make([]string, 0, len(periods))
	for _, p := range periods {
		parts = append(parts, fmt.Sprintf("%04d-%04d-%02d", p.startMin, p.endMin, p.days))
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

// weekdayMask 把星期列表转成位掩码；1=周一 ... 7=周日。
func weekdayMask(days []int) (uint8, error) {
	var mask uint8
	for _, d := range days {
		if d < 1 || d > 7 {
			return 0, fmt.Errorf("星期取值应在 1-7（1=周一，7=周日）: %d", d)
		}
		mask |= 1 << d
	}
	return mask, nil
}

// priceWindowsLabel 把规则时段显示成更易读的文案。
func priceWindowsLabel(windows []PricePeriod) string {
	if len(windows) == 0 {
		return "全天"
	}
	parts := make([]string, 0, len(windows))
	for _, w := range windows {
		label := strings.TrimSpace(w.Start) + "-" + strings.TrimSpace(w.End)
		if len(w.Days) > 0 {
			label += "(" + weekdayLabel(w.Days) + ")"
		}
		parts = append(parts, label)
	}
	return strings.Join(parts, "、")
}

// weekdayLabel 把星期列表显示成更易读的文案。
func weekdayLabel(days []int) string {
	names := []string{"", "周一", "周二", "周三", "周四", "周五", "周六", "周日"}
	if len(days) == 5 {
		workdays := true
		for i, d := range days {
			if d != i+1 {
				workdays = false
				break
			}
		}
		if workdays {
			return "工作日"
		}
	}
	parts := make([]string, 0, len(days))
	for _, d := range days {
		if d >= 1 && d <= 7 {
			parts = append(parts, names[d])
		}
	}
	return strings.Join(parts, "/")
}

// priceModelLabel 把通配模型名显示成更易读的文案。
func priceModelLabel(model string) string {
	if strings.TrimSpace(model) == "" || model == "*" {
		return "全部模型"
	}
	return model
}
