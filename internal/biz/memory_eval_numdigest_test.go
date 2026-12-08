package biz

import (
	"testing"
)

// TestParseEvalNumericAtoms covers AMC P3-c：同键主题数值三元组抽取。
// 日期形态（2025年5月6日 / 2025-05-06）必须先被遮蔽，绝不进序列；
// 单位用字符类捕获（任意语言单位都能存活），连接词不做意图式枚举。
func TestParseEvalNumericAtoms(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		stmt string
		want []EvalNumericAtom
	}{
		{"中文步数", "user: 本周步数是3200步", []EvalNumericAtom{{Topic: "步数", Value: 3200, Unit: "步"}}},
		{"中文血压双值", "user: 早上血压128/86mmHg", []EvalNumericAtom{{Topic: "血压", Value: 128, Unit: ""}}},
		{"中文体重", "user: 今天体重75.3公斤", []EvalNumericAtom{{Topic: "体重", Value: 75.3, Unit: "公斤"}}},
		{"英文 steps", "user: my steps were 4500 steps", []EvalNumericAtom{{Topic: "steps", Value: 4500, Unit: ""}}},
		{"英文 weight", "user: weight dropped to 180 lb", []EvalNumericAtom{{Topic: "weight", Value: 180, Unit: ""}}},
		{"同主题多值继承", "user: 本周步数分别是3200、4500、2800步", []EvalNumericAtom{
			{Topic: "步数", Value: 3200, Unit: ""},
			{Topic: "步数", Value: 4500, Unit: ""},
			{Topic: "步数", Value: 2800, Unit: "步"},
		}},
		{"日期不进序列", "user: 我在2025年5月6日走了3200步", []EvalNumericAtom{{Topic: "走", Value: 3200, Unit: "步"}}},
		{"ISO 日期不进序列", "user: on 2025-05-06 I walked 3200 steps", []EvalNumericAtom{{Topic: "walked", Value: 3200, Unit: ""}}},
		{"无数值", "user: 我喜欢蓝色", nil},
		{"纯日期", "user: 今天是2025年5月7日", nil},
		{"手机号不进序列", "user: 我的手机号是13812345678", nil},
		{"身份证不进序列", "user: 身份证号是110101199001011234", nil},
		{"银行卡不进序列", "user: 卡号是6222021001116245", nil},
		// 拉丁月/裸年份同样是日历语法——"May 1"/"in 2025" 绝不成序列。
		{"拉丁月日期不进序列", "user: my birthday is May 1", nil},
		{"拉丁月倒装不进序列", "user: the trip was on 3rd of June", nil},
		{"裸年份不进序列", "user: I moved here in 2025", nil},
		{"中文裸年份不进序列", "user: 我1990年出生", nil},
		// 的 是领属助词不是主题：「我的体重」主题须归一到 体重。
		{"领属助词剥除", "user: 我的体重是75公斤", []EvalNumericAtom{{Topic: "体重", Value: 75, Unit: "公斤"}}},
		// AMC P3 评审 C4：标签词+短数字是标识符语法（覆盖 是/为/冒号 连接），
		// 绝不成度量序列——「工号3688」这类正是 ≥8 位守卫的盲区。
		{"工号冒号遮蔽", "user: 我的工号:3688 记住了", nil},
		{"工号是字遮蔽", "user: 我的工号是9527", nil},
		{"尾号遮蔽", "user: 银行卡尾号3688 别泄露", nil},
		{"英文 id 遮蔽", "user: my employee id: 3688 works", nil},
		{"英文 id-is 遮蔽", "user: my id is 3688 now", nil},
		// AMC P3 评审 C4：单位捕获吞下语气词（了/的/是…）时双侧剥除——
		// 「3200步了」单位是 步 不是 步了。
		{"单位语气词剥除", "user: 今天走了3200步了", []EvalNumericAtom{{Topic: "走", Value: 3200, Unit: "步"}}},
		{"单位语气词剥除2", "user: 他体重涨到75公斤了", []EvalNumericAtom{{Topic: "体重", Value: 75, Unit: "公斤"}}},
		// AMC P3 评审 C6：假设句（如果…就/if…would）是反事实，绝不成序列。
		{"假设句跳过", "user: 如果我练出毛病就少跑2000步", nil},
		{"if-would 跳过", "user: if I trained harder I would run 8000 steps", nil},
		// AMC P3 评审 round-3 F2/F3/F4：遮罩跨语统一——CN 标签连字符、EN
		// 过去时（was/were）、拉丁标签+CN 连接词（及镜像）都是标识符语法。
		{"工号连字符遮蔽", "user: 我的工号-9527 已经用了三年", nil},
		{"订单号连字符遮蔽", "user: 订单号-1234 快到了", nil},
		{"英文 id-was 遮蔽", "user: my employee id was 3688 last year", nil},
		{"英文 code-was 遮蔽", "user: the code was 5000", nil},
		{"拉丁标签中文连接遮蔽", "user: 我的id是9527", nil},
		{"拉丁标签为字遮蔽", "user: 我的uid为3688", nil},
		{"中文标签is连接遮蔽", "user: 工号is9527", nil},
		// AMC P3 评审 round-4 G5：全角连接符（＃）、破折号（–—）与全角空格
		// （\x{3000}）同属标识符连接语法。
		{"工号破折号遮蔽", "user: 我的工号—9527，同事工号–8899", nil},
		{"编号全角井号遮蔽", "user: 编号＃9527", nil},
		{"工号全角空格遮蔽", "user: 工号　9527", nil},
		// round-4 G6：EN 复数标签 + are 动词——"the ids are 3688" 原样
		// 裸落会把尾号吸进序列。
		{"复数id-are遮蔽", "user: the ids are 3688", nil},
		{"复数code-are遮蔽", "user: recovery codes are 4043", nil},
		{"复数ssn遮蔽", "user: our ssns were 1234", nil},
		// AMC P3 评审 round-5 F1：动词+标点叠连（是：/是-/是＃）同属标识
		// 符连接语法——连接组放宽零到多，口语叠连不再把尾号吸进序列。
		{"工号是冒号叠连遮蔽", "user: 我的工号是：9527", nil},
		{"尾号是破折叠连遮蔽", "user: 银行卡尾号是-3688", nil},
		{"编号是井号叠连遮蔽", "user: 编号是＃1234", nil},
		// round-5 F2：分隔符扩 NBSP/窄空格族——网页/Office 粘贴的
		// U+00A0/U+202F 不再是掩码缝隙（工号<U+00A0>9527 / 订单号<U+202F>3688）。
		{"工号NBSP遮蔽", "user: 我的工号 9527", nil},
		{"订单号NNBSP遮蔽", "user: 订单号 3688", nil},
		// round-5 F2（同类）：拉丁月份分隔也吃非 ASCII 空白。
		{"拉丁月NBSP不进序列", "user: my birthday is May 1", nil},
		// 遮罩不得误伤度量："were" 不误掩非标签词的步数。
		{"步数were不误掩", "user: my steps were 4500 steps", []EvalNumericAtom{{Topic: "steps", Value: 4500, Unit: ""}}},
		// AMC P3 评审 round-6（wf_4a116bcd-373 NUMDIGEST-DATEMASK-GREED）：
		// 月份枚举锚定——marathons/junior/mayonnaise 这类月份前缀词不再把
		// 真实计数抹成日期（归一化把冠词 "a" 当主题前缀填充剥除，"i ate"
		// 的主题余体归一到 "te"——主题语法优先于空，记录在案）。
		{"拉丁月前缀marathons不弃计数", "user: i ran 3 marathons this year", []EvalNumericAtom{{Topic: "ran", Value: 3, Unit: ""}}},
		{"拉丁月前缀junior不弃计数", "user: junior devs did 5 code reviews", []EvalNumericAtom{{Topic: "did", Value: 5, Unit: ""}}},
		{"拉丁月前缀mayonnaise不弃计数", "user: i ate 2 jars of mayonnaise", []EvalNumericAtom{{Topic: "te", Value: 2, Unit: ""}}},
		// 对照：真实拉丁月（含缩写与点号）照常遮蔽，计数不得进序列。
		{"缩写月倒装不进序列", "user: the trip was on 5 jun", nil},
		{"缩写月点号不进序列", "user: we met on jun. 5th", nil},
		// round-6 NUMDIGEST-EN-ATTACHED-LEAK：EN 标签与数字间本无词边界——
		// 「id3688」「code3688」同属标识符语法；去掉标签尾部 \b 后靠标签
		// 前的 \b 防 'decoded' 类误掩（护卫负例）。
		{"EN粘连id遮蔽", "user: order id3688", nil},
		{"EN粘连uid遮蔽", "user: my uid3688 please", nil},
		{"EN粘连code遮蔽", "user: the code3688 now", nil},
		{"decoded不误掩", "user: the decoded message was 180 words", []EvalNumericAtom{{Topic: "message", Value: 180, Unit: ""}}},
		// AMC P3 评审 round-7（wf_ff08a315-e85 R6-DIM-3）：主语省略句首
		// Will 的反事实头整剔——幻影序列不得播种。
		{"主语省略will反事实不进序列", "user: Will run 10000 steps tomorrow, if my knee heals.", nil},
		// AMC P3 评审 round-9（wf_8826035b-de6 R9-WOULD-CONTRACTION-D）：'d
		// 缩约反事实与 will 同权整剔——幻影序列不得播种。
		{"缩约d反事实不进序列", "user: I'd run 10000 steps tomorrow, if my knee heals", nil},
		// AMC P3 评审 round-10 R10-B（wf_a37fb23c-68f R9-D-HAD-COLLISION/
		// R9-DIM-NUMDIGEST-2，3/3S）：完美副词强解 had 义——事实过去完成
		// 体的数值观察不再被 'd 门禁整剔，照播序列。
		{"过去完成already步数保留", "user: if it rains. i'd already walked 8000 steps by noon.", []EvalNumericAtom{{Topic: "walked", Value: 8000, Unit: ""}}},
		{"过去完成said-if步数保留", "user: I'd already run 5 miles when she said if I wanted to go further", []EvalNumericAtom{{Topic: "run", Value: 5, Unit: ""}}},
		// AMC P3 评审 round-11（wf_131bb935-690 R10-B-NEVER-EVER-HAD，
		// 3/3S）：never 非 had 强解副词——'d never 回归反事实整剔，幻影
		// 序列不得播种（round-10 曾误当事实保留）。
		{"缩约d-never反事实不进序列", "user: if it rained, i'd never run 8000 steps", nil},
		{"缩约d-never混合句整剔", "user: if it rains, i will stay home. i'd never walk 8000 steps in the rain.", nil},
		// AMC P3 评审 round-12（wf_5b9a6f48-cfc R11-NUMDIGEST-RESCUE-
		// HEAD-WINDOW，3/3S）：'d 判定改位置限界+全句形状——round-11 头
		// 窗截断体 "i'd already " 在双腿 had 制下误读 would，把事实过去
		// 完成观察重新逐出序列；round-12 复原 round-10 存留语义。
		{"过去完成多从句步数复原", "user: if it rains. i will stay home. i'd already walked 8000 steps by noon.", []EvalNumericAtom{{Topic: "walked", Value: 8000, Unit: ""}}},
		// round-12 R12-B 黏着否定模态合并不对称（R11-B-UNCONTRACTED-
		// MODAL-PERFECT，SRS）：「wouldn't」结果原子胶上 if 原子整剔——
		// 幻影 {walk,8000} 不再播种序列。
		{"黏着否定模态幻影序列整剔", "user: if you had paid me. i wouldn't have walked 8000 steps.", nil},
		// AMC P3 评审 round-3 F6：混合句只收事实从句——真实观测进序列，
		// 反事实尾句剔除；条件后的结果从句（含 就/would）同样剔除。
		{"混合句收事实弃假设", "user: 我今天走了8000步，如果状态好明天就走10000步", []EvalNumericAtom{{Topic: "走", Value: 8000, Unit: "步"}}},
		{"逗号式假设整句剔除", "user: 如果明天下雨，我就不跑10公里", nil},
		{"逗号式if-would整句剔除", "user: if I trained harder, I would run 8000 steps", nil},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := ParseEvalNumericAtoms(tc.stmt)
			if len(got) != len(tc.want) {
				t.Fatalf("ParseEvalNumericAtoms(%q) = %+v, want %+v", tc.stmt, got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("atom[%d] = %+v, want %+v", i, got[i], tc.want[i])
				}
			}
		})
	}
}

// TestEvalNumSeriesRollup pins the rolling counters + canonical digest line
// round-trip：渲染出的摘要行必须能被 ParseEvalSeriesDigest 原样解析回去
// （写侧下次滚动要读旧行）。趋势按 (last-first)/天数/|mean| 线性外推。
func TestEvalNumSeriesRollup(t *testing.T) {
	t.Parallel()
	var s EvalNumSeries
	s.Topic = "步数"
	s.Add(4100, "步", "2025-05-01")
	s.Add(3200, "步", "2025-05-03")
	s.Add(5600, "步", "2025-05-05")
	s.Add(1800, "步", "2025-05-07")
	if s.Count != 4 || s.Min != 1800 || s.Max != 5600 || s.Last != 1800 || s.LastUnit != "步" {
		t.Fatalf("counters wrong: %+v", s)
	}
	if mean := s.Mean(); mean < 3674.9 || mean > 3675.1 {
		t.Fatalf("Mean() = %v, want ~3675", mean)
	}
	digest := s.RenderEvalSeriesDigest()
	back, ok := ParseEvalSeriesDigest(digest)
	if !ok {
		t.Fatalf("digest does not round-trip: %q", digest)
	}
	if back.Count != s.Count || back.Last != s.Last || back.FirstDay != s.FirstDay || back.LastDay != s.LastDay || back.FirstValue != s.FirstValue {
		t.Fatalf("round-trip mismatch: %+v vs %+v", back, s)
	}
	// AMC P3 评审 C3：sum 字段精确回合——再滚动零漂移（mean 只 %.1f 时可
	// 不行，逐轮回滚 → sum≈round(mean)×count 累计偏差）。
	if back.Sum != s.Sum {
		t.Fatalf("Sum must round-trip exactly: got %v, want %v (digest %q)", back.Sum, s.Sum, digest)
	}
	// AMC P3 评审 C5：canonical 识别是整行匹配，不是裸前缀——
	// 「[series-digest: 步数]」这种残缺/注入口吻不得当作派生行。
	if !IsEvalSeriesDigestStatement(digest) {
		t.Fatalf("rendered digest must be canonical: %q", digest)
	}
	if IsEvalSeriesDigestStatement("[series-digest: 步数]") || IsEvalSeriesDigestStatement("[series-digest:") {
		t.Fatal("bare prefix without canonical field layout must not be a digest")
	}
	// AMC P3 评审 C4：count≥2 才配置顶；单观测 digest 复述原子本身，是噪声。
	if !IsEvalSeriesDigestPinworthy(digest) {
		t.Fatal("multi-observation digest must be pinworthy")
	}
	// C3 回退路径：老行无 sum 字段 → Sum=mean×count（3675.0×4=14700 精确）。
	legacy := "[series-digest: 步数] count=4 last=1800步 mean=3675.0步 min=1800步 max=5600步 firstValue=4100步 firstDay=2025-05-01 lastDay=2025-05-07"
	lb, ok := ParseEvalSeriesDigest(legacy)
	if !ok || lb.Sum != 14700 {
		t.Fatalf("legacy no-sum line must fall back to mean*count: ok=%v sum=%v", ok, lb.Sum)
	}
	if !IsEvalSeriesDigestStatement(legacy) {
		t.Fatal("legacy no-sum line must still be canonical")
	}
	// 趋势文本必须出现（上升/下降/平稳 与 /day 后缀 或 CN 后缀），供 judge 直接引用。
	if got := s.TrendText(); got == "" {
		t.Fatal("TrendText must not be empty for a multi-point series")
	}
	// 下降序列
	var d EvalNumSeries
	d.Add(90, "kg", "2025-04-01")
	d.Add(85, "kg", "2025-05-01")
	if ttxt := d.TrendText(); ttxt == "" {
		t.Fatal("descending series must render a trend")
	}
	// 单点无趋势；count=1 digest 不配置顶（评审 C4）。
	var one EvalNumSeries
	one.Add(3200, "步", "2025-05-07")
	one.Topic = "步数"
	if got := one.TrendText(); got != "" {
		t.Fatalf("single-point series must have no trend, got %q", got)
	}
	if IsEvalSeriesDigestPinworthy(one.RenderEvalSeriesDigest()) {
		t.Fatal("single-observation digest must not be pinworthy")
	}
	// 非摘要行解析失败
	if _, ok := ParseEvalSeriesDigest("[2025-05-07 · sess-x] user: 我喜欢红色"); ok {
		t.Fatal("non-digest statement must not parse")
	}
	// AMC P3 评审 round-3 F1：exponent 记数值的完整回合——formatEvalNumValue
	// ('g') 对极端量级吐 %e，regex 所有值字段必须同行放行；否则 last/min/
	// max/firstValue 静默解析成 1（单位吞 e-05 尾巴），腐坏随轮转永驻。
	var es EvalNumSeries
	es.Topic = "浓度"
	es.Add(1e-05, "g", "2026-01-01")
	es.Add(5, "g", "2026-01-02")
	eLine := es.RenderEvalSeriesDigest()
	eb, ok := ParseEvalSeriesDigest(eLine)
	if !ok {
		t.Fatalf("exponent digest must parse: %q", eLine)
	}
	if eb.Min != 1e-05 || eb.FirstValue != 1e-05 || eb.Last != 5 || eb.Sum != es.Sum || eb.LastUnit != "g" {
		t.Fatalf("exponent round-trip corrupted: %+v (line %q)", eb, eLine)
	}
	if !IsEvalSeriesDigestStatement(eLine) {
		t.Fatalf("exponent digest must be canonical: %q", eLine)
	}
	var big EvalNumSeries
	big.Topic = "tokens"
	big.Add(2e6, "", "2026-01-01")
	big.Add(2e20, "", "2026-01-03")
	bLine := big.RenderEvalSeriesDigest()
	bb, ok := ParseEvalSeriesDigest(bLine)
	if !ok || bb.Min != 2e6 || bb.Max != 2e20 || bb.Sum != big.Sum {
		t.Fatalf("large-magnitude round-trip corrupted: ok=%v %+v (line %q)", ok, bb, bLine)
	}
	// round-3b：e/E 起头单位不得被宽松值类吞食——「5eV」必须解析为 5+eV
	// （宽松类贪吃成 "5e"→ParseFloat 归零，腐坏渲染单位）。
	var ev EvalNumSeries
	ev.Topic = "能量"
	ev.Add(5, "eV", "2026-01-01")
	ev.Add(7, "eV", "2026-01-02")
	evLine := ev.RenderEvalSeriesDigest()
	evb, ok := ParseEvalSeriesDigest(evLine)
	if !ok || evb.Last != 7 || evb.Min != 5 || evb.LastUnit != "eV" || evb.Sum != 12 {
		t.Fatalf("e-leading unit round-trip corrupted: ok=%v %+v (line %q)", ok, evb, evLine)
	}
	if !IsEvalSeriesDigestStatement(evLine) {
		t.Fatalf("eV digest must be canonical: %q", evLine)
	}
	// plain 小数值不受值类变更影响（decimal 依然精确）。
	var plain EvalNumSeries
	plain.Topic = "步数"
	plain.Add(3200, "步", "2026-01-01")
	plain.Add(4500, "步", "2026-01-02")
	pLine := plain.RenderEvalSeriesDigest()
	pb, ok := ParseEvalSeriesDigest(pLine)
	if !ok || pb.Last != 4500 || pb.Min != 3200 || pb.LastUnit != "步" || pb.Sum != 7700 {
		t.Fatalf("plain round-trip regressed: %+v (line %q)", pb, pLine)
	}
}
