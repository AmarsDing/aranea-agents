package biz

import "testing"

// TestLooksLikeConstraintStatement_EvalExt covers the AMC C3-A Q7a cue
// extensions (AMC C3 修复 #2 收紧后为 如果/每当/只要/规定/规则/whenever/
// if…then/policy；裸字串 若/按照 因误伤面移出清单).
func TestLooksLikeConstraintStatement_EvalExt(t *testing.T) {
	t.Parallel()
	cases := []struct {
		stmt string
		want bool
	}{
		{"如果明天下雨我就取消露营", true},
		// #2: 裸「若」字串误伤 若干/若隐若现，收紧后不再命中；
		// 「若…就」式规则改由 假设句守卫在检索后的 supersede 阶段拦截。
		{"若客户再来电话就转给我", false},
		{"若干问题待解决", false},
		{"每当有人进门要说欢迎", true},
		{"只要订单超过一百就免运费", true},
		// #2: 「按照计划执行」是程序性陈述而非规则，裸「按照」已移出。
		{"按照公司流程报销需要发票", false},
		{"公司有规定要打卡", true},
		{"他喜欢研究规则怪谈", true},
		{"Whenever it rains, take an umbrella", true},
		{"If it rains then stay home", true},
		{"Company policy forbids smoking here", true},
		{"I always drink coffee in the morning", false},
		{"我喜欢喝拿铁", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := LooksLikeConstraintStatement(tc.stmt); got != tc.want {
			t.Errorf("LooksLikeConstraintStatement(%q) = %v, want %v", tc.stmt, got, tc.want)
		}
	}
}

// TestIsHypotheticalStatement covers 修复 #2: conditional 句式仅入约束归类
// （G 维度可检索），但绝不允许 supersede 任何在册事实。
func TestIsHypotheticalStatement(t *testing.T) {
	t.Parallel()
	cases := []struct {
		stmt string
		want bool
	}{
		{"如果我搬到上海就退租", true},
		{"假如涨价则停止订阅", true},
		{"要是明天下雨便取消出行", true},
		{"我会取消露营", false},
		{"如果明天下雨", false}, // 无结果标记 → 非假设句
		{"明天就出发", false},  // 无 如果 → 非假设句
		{"If I move to Berlin then I can bike", true},
		{"I would move there", false}, // 无定语从句 → 非假设句
		{"", false},
	}
	for _, tc := range cases {
		if got := IsHypotheticalStatement(tc.stmt); got != tc.want {
			t.Errorf("IsHypotheticalStatement(%q) = %v, want %v", tc.stmt, got, tc.want)
		}
	}
}

// TestShouldSupersedeSameSlotFact_Hypothetical pins 修复 #2: 假设句命中 live
// 槽位也不失效在册居住事实；非假设的新值照常 supersede。
// AMC P3 评审 round-4 G10（WIRING-1）：守卫改走剥离体——混合句「事实头+
// 反事实尾」剥离后仍有事实余体，照常参与同槽失效；纯假设仍永久屏蔽。
func TestShouldSupersedeSameSlotFact_Hypothetical(t *testing.T) {
	t.Parallel()
	old := "我住在杭州"
	kind := "preference"
	if !ShouldSupersedeSameSlotFact(kind, old, kind, "我搬到上海了") {
		t.Fatal("real move should supersede old residence")
	}
	if ShouldSupersedeSameSlotFact(kind, old, kind, "如果我搬到上海就退租") {
		t.Fatal("hypothetical must never supersede the live residence fact")
	}
	// G10：剥离后非空的事实余体（蓝色）照常失效同槽旧值（红色）。
	if !ShouldSupersedeSameSlotFact(kind, "我最喜欢的颜色是红色", kind, "我最喜欢的颜色是蓝色，如果看腻了就换成绿色") {
		t.Fatal("mixed statement with factual head must supersede the old slot value")
	}
	// G10：剥离后为空（纯假设）仍不触发失效。
	if ShouldSupersedeSameSlotFact(kind, "我最喜欢的颜色是红色", kind, "如果看腻了就把最喜欢的颜色换成绿色") {
		t.Fatal("fully hypothetical statement must not supersede")
	}
	// AMC P3 评审 round-5 F4（G10-slot-key-unstripped-tail）：槽位键取自
	// 剥离体——「搬到」只存在于被剔除的反事实尾巴时，整句不得被钉到
	// live 槽墓碑真实住址；事实头自带真实搬家事实时照常 supersede。
	if ShouldSupersedeSameSlotFact(kind, old, kind, "我今天心情特别好，如果项目结束我就搬到杭州住") {
		t.Fatal("slot keyword living only in the dropped hypothetical tail must not pin the statement to that slot")
	}
	if ShouldSupersedeSameSlotFact(kind, old, "constraint", "如果项目顺利，我就搬到上海") {
		t.Fatal("fully hypothetical move statement must not supersede")
	}
	if !ShouldSupersedeSameSlotFact(kind, old, kind, "我现在搬到上海了，如果不喜欢就搬回来") {
		t.Fatal("factual move head must still supersede after tail stripping")
	}
	// round-5 F6（P3R4-PIN-HYPO-1）：EN 裸 will 反事实同样永久屏蔽——
	// 「if i save enough i will live in tokyo」不得顶替真实住址。
	if ShouldSupersedeSameSlotFact("preference", "i live in hangzhou", "preference", "if i save enough i will live in tokyo") {
		t.Fatal("EN bare-will counterfactual must not supersede the live residence fact")
	}
	// AMC P3 评审 round-6（wf_4a116bcd-373 P3R5-HYPO-1）：跨句动词不再缴械
	// 句界后的从句首条件——will 反事实依旧永久屏蔽真实住址（剥离余体
	// 「i'll tell you tomorrow」无槽位键，旧值存活）。
	if ShouldSupersedeSameSlotFact("preference", "i live in hangzhou", "preference", "i'll tell you tomorrow. if it works i will live in tokyo") {
		t.Fatal("clause-initial conditional after a sentence boundary must not be disarmed by a prior-sentence verb")
	}
	// round-6 F1-SLOT：旧侧槽位键同样取自剥离体——旧心情陈述的反事实尾
	// 巴不再把它钉进 live 槽，真实搬家照常失效真正的旧住址而非墓碑心情句。
	if ShouldSupersedeSameSlotFact("constraint", "我今天心情特别好，如果项目结束我就搬到杭州住", "preference", "我现在搬到上海了") {
		t.Fatal("old-side slot key must come from the stripped statement — a hypothetical tail never claims the live slot")
	}
	// round-6 P3R5-HYPO-3：条件后置的 will 反事实头整体剔除 → 不触发失效。
	if ShouldSupersedeSameSlotFact("preference", "i live in hangzhou", "preference", "i will live in tokyo, if my visa is approved") {
		t.Fatal("postposed-condition will-head counterfactual must strip to empty and never supersede")
	}
	// AMC P3 评审 round-7（wf_ff08a315-e85 R6-C-1）：'!' 拼接句的跨句
	// 动词同样缴械——will 反事实永久屏蔽真实住址（同 '.' 形态）。
	if ShouldSupersedeSameSlotFact("preference", "i live in hangzhou", "preference", "i'll tell you tomorrow! if it works i will live in tokyo") {
		t.Fatal("clause-initial conditional after an exclamation boundary must not be disarmed by a prior-sentence verb")
	}
	// round-7 R6-DIM-3：主语省略的句首 Will 反事实整体剔除 → 不触发失效。
	if ShouldSupersedeSameSlotFact("preference", "i live in hangzhou", "preference", "will move to tokyo, if my visa is approved") {
		t.Fatal("subject-dropped will-head counterfactual must strip to empty and never supersede")
	}
	// AMC P3 评审 round-9（wf_8826035b-de6 R9-WOULD-CONTRACTION-D，3/3S）：
	// 'd 缩约反事实与 will/would 同权——全部门禁纳入 'd，不得顶替真实住址。
	if ShouldSupersedeSameSlotFact("preference", "i live in hangzhou", "preference", "i'd live in tokyo if i got the job") {
		t.Fatal("'d counterfactual must not supersede the live residence fact")
	}
	// round-9 R9-C（wf_8826035b-de6 R9-F1/R9-1，3/3S）：round-8 的 found-out
	// 放行让 whether 转述句以事实身份进槽——其内嵌模态内容（would live in）
	// 受模态前缀管辖检查，liveStatementRe 的主语无关命中不再钉进 live 槽
	// 墓碑真实住址。
	if ShouldSupersedeSameSlotFact("preference", "i live in hangzhou", "preference", "i found out if she would live in boston") {
		t.Fatal("modal-governed live-verb content inside a kept whether-report must not claim the live slot")
	}
	// AMC P3 评审 round-10 R10-A 恢复（wf_a37fb23c-68f R9-VE-OVERGARD/
	// R9-REG-1，3/3S）：'ve 完成体居住主张与 't 搬离否定重回 live 槽
	// 治理——round-9 缩略臂曾把它们永久逐出同槽失效链。
	if !ShouldSupersedeSameSlotFact("preference", "i've lived in boston for 10 years", "preference", "i moved to new york") {
		t.Fatal("perfect-aspect residence assertion must stay governable by a later real move")
	}
	if !ShouldSupersedeSameSlotFact("preference", "i live in paris", "preference", "i don't live in paris anymore") {
		t.Fatal("negated move-out must invalidate the stored same-slot residence")
	}
	// round-10 R10-C（wf_a37fb23c-68f R9-GAP-2，3/3S）：无模态的 whether
	// 第三方内容（she lives in…）同样不钉 live 槽——模态守卫覆盖不到
	// 的陈述现在经第三方头段代词屏除。
	if ShouldSupersedeSameSlotFact("preference", "i live in hangzhou", "preference", "i found out whether she lives in boston") {
		t.Fatal("non-modal third-party whether-report must not claim the live slot")
	}
	// round-10 R10-C CN 线（同 finding）：第三方搬迁内容走搬到分支也
	// 不顶替真实住址。
	if ShouldSupersedeSameSlotFact("preference", "我住在杭州", "preference", "我打听她是不是搬到上海了") {
		t.Fatal("third-party move report must not tombstone the user's real residence")
	}
	// AMC P3 评审 round-11（wf_131bb935-690，9 确认全 3/3S）：四根因的
	// 顶替防线——(1) never 不再强解 had，'d never 回归反事实不顶替；
	// (2) 模态黏着 've / 否定模态 n't 不钉槽不顶替；(3) 领属/亲属/第三人
	// 称黏着头段陈述他人居住不顶替；(4) 否定/险些搬迁（never/almost
	// moved）不顶替真实住址。
	if ShouldSupersedeSameSlotFact("preference", "i live in hangzhou", "preference", "i'd never live in tokyo, if you paid me") {
		t.Fatal("'d never + condition is counterfactual, must not supersede")
	}
	if ShouldSupersedeSameSlotFact("preference", "i live in hangzhou", "preference", "i could've lived in boston") {
		t.Fatal("modal-glued 've is counterfactual, must not supersede")
	}
	if ShouldSupersedeSameSlotFact("preference", "i live in hangzhou", "preference", "i wouldn't live in tokyo") {
		t.Fatal("negated modal is counterfactual, must not supersede")
	}
	if ShouldSupersedeSameSlotFact("preference", "i live in hangzhou", "preference", "my dad lives in boston") {
		t.Fatal("kin-noun head is a third party's residence, must not supersede")
	}
	if ShouldSupersedeSameSlotFact("preference", "i live in hangzhou", "preference", "she's lived in boston for years") {
		t.Fatal("third-party clitic head must not supersede")
	}
	if ShouldSupersedeSameSlotFact("preference", "i live in hangzhou", "preference", "his parents live in berlin") {
		t.Fatal("possessive third-party head must not supersede")
	}
	if ShouldSupersedeSameSlotFact("preference", "我住在杭州", "preference", "我爸住在上海") {
		t.Fatal("CN kin-noun head must not supersede")
	}
	if ShouldSupersedeSameSlotFact("preference", "i live in lyon", "preference", "i never moved to paris") {
		t.Fatal("never-moved is a non-event, must not supersede")
	}
	if ShouldSupersedeSameSlotFact("preference", "i live in lyon", "preference", "i almost moved to paris") {
		t.Fatal("almost-moved is a non-event, must not supersede")
	}
	// AMC P3 评审 round-12（wf_5b9a6f48-cfc，8 确认）：顶替防线补账——
	// 叠缩/否定完成模态、险些副词、老头式亲属与 CN 非亲属第三方均不
	// 顶替真实住址；冻结残余 (w) 的拼写式肯定模态维持顶替（陪审团
	// RRR 裁断）。
	if ShouldSupersedeSameSlotFact("preference", "i live in hangzhou", "preference", "i'd've lived in boston") {
		t.Fatal("stacked 'd've contraction is counterfactual, must not supersede")
	}
	if ShouldSupersedeSameSlotFact("preference", "i live in hangzhou", "preference", "i wouldn't have lived in lyon") {
		t.Fatal("negated modal perfect is counterfactual, must not supersede")
	}
	if ShouldSupersedeSameSlotFact("preference", "i live in lyon", "preference", "i nearly moved to paris") {
		t.Fatal("nearly-moved is a non-event, must not supersede")
	}
	if ShouldSupersedeSameSlotFact("preference", "我住在杭州", "preference", "我差点搬到上海") {
		t.Fatal("CN near-move is a non-event, must not supersede")
	}
	if ShouldSupersedeSameSlotFact("preference", "我住在杭州", "preference", "我老爸住在上海") {
		t.Fatal("old-headed CN kin must not supersede")
	}
	if ShouldSupersedeSameSlotFact("preference", "我住在杭州", "preference", "我同事住在上海") {
		t.Fatal("CN non-kin third party must not supersede")
	}
	if !ShouldSupersedeSameSlotFact("preference", "i live in lyon", "preference", "i could have lived in boston") {
		t.Fatal("spelled-out positive modal stays frozen (RRR) and keeps superseding")
	}
	// AMC P3 评审 round-13（wf_e6c15fda-687，5 确认）：填补副词的
	// n't-模态+have、的-领属第三方、差一点 与裸条件头均不顶替真实住址；
	// 事实头+条件尾的混合句照常顶替（剥离体守卫不受影响）。
	if ShouldSupersedeSameSlotFact("preference", "i live in lyon", "preference", "i wouldn't even have lived in lyon") {
		t.Fatal("filler-backed n't-modal have chain is counterfactual, must not supersede")
	}
	if ShouldSupersedeSameSlotFact("preference", "我住在杭州", "preference", "我的邻居居住在天津") {
		t.Fatal("possessive third party must not supersede")
	}
	if ShouldSupersedeSameSlotFact("preference", "我住在杭州", "preference", "我差一点就搬到上海了") {
		t.Fatal("cha-yi-dian near-event must not supersede")
	}
	if ShouldSupersedeSameSlotFact("preference", "我住在杭州", "preference", "如果我搬到上海。我差点退租。") {
		t.Fatal("orphan CN condition without co-located outcome must not supersede")
	}
	// AMC P3 评审 round-14（wf_2bb17655-6c2 评审 6 发现 + wf_aad78a18-36d
	// 投票 6 确认 0 击杀）：EN 孤儿条件、的/们/老-infix 第三方与非居住槽
	// 条件头均不顶替在册真实事实；关键词前的事实头 + 条件尾照常顶替。
	if ShouldSupersedeSameSlotFact("preference", "i live in lyon", "preference", "if i moved to shanghai") {
		t.Fatal("orphan EN condition must not supersede the real residence (R14-A)")
	}
	if ShouldSupersedeSameSlotFact("preference", "i live in lyon", "preference", "if i live in shanghai") {
		t.Fatal("orphan EN live-in condition must not supersede (R14-A)")
	}
	if ShouldSupersedeSameSlotFact("preference", "我住在杭州", "preference", "我的妈妈住在上海") {
		t.Fatal("possessive kin third party must not supersede (R14-B)")
	}
	if ShouldSupersedeSameSlotFact("preference", "我住在杭州", "preference", "我们的同事住在上海") {
		t.Fatal("men-possessive third party must not supersede (R14-B)")
	}
	if ShouldSupersedeSameSlotFact("preference", "我最喜欢的颜色是红色", "preference", "如果看腻了，我最喜欢的颜色换成绿色") {
		t.Fatal("orphan condition on favorite must not supersede (R14-C)")
	}
	if ShouldSupersedeSameSlotFact("preference", "我入职了华为", "preference", "如果我换工作") {
		t.Fatal("orphan condition on job must not supersede (R14-C)")
	}
	if ShouldSupersedeSameSlotFact("preference", "我的手机号是13800001111", "preference", "如果我换手机号") {
		t.Fatal("orphan condition on phone must not supersede (R14-C)")
	}
	if !ShouldSupersedeSameSlotFact("preference", "我的手机号是13800001111", "preference", "我换了手机号，如果旧号有人找就告诉我") {
		t.Fatal("factual phone head with conditional tail must still supersede")
	}
}

// TestPreferenceSlotKey_EvalExt covers the AMC C3-A Q7c slot extensions
// (搬到/搬去/moved to→live, 换工作/入职/新工作→job, 手机号/电话号码→phone).
func TestPreferenceSlotKey_EvalExt(t *testing.T) {
	t.Parallel()
	cases := []struct {
		stmt string
		want string
	}{
		{"我搬到了上海", "live"},
		// AMC P3 评审 round-10（wf_a37fb23c-68f R9-GAP-2，3/3S）：第三方
		// 搬迁陈述不是用户自己的居住槽——「她搬去了北京」的头段含第三方
		// 代词（她），不再钉 live 槽（原裸 Contains 语义订正）。
		{"她搬去了北京", ""},
		{"I moved to Berlin last month", "live"},
		{"我换工作了", "job"},
		{"我入职了新的互联网公司", "job"},
		{"我找到了一份新工作", "job"},
		{"我的手机号是13800001111", "phone"},
		{"我的电话号码是13800001111", "phone"},
		{"我最喜欢的颜色是红色", "favorite:颜色"},
		{"今天天气不错", ""},
		// AMC P3 评审 round-9 R9-C（wf_8826035b-de6 R9-F1/R9-1）：whether
		// 转述句内嵌的模态管辖内容（would live in）不产生 live 槽位键——
		// found-out 放行只恢复事实身份，不恢复槽位治理权。
		{"I found out if she would live in Boston", ""},
		// R9-C 正向护卫：无语义模态前缀的真实居住主张照常进 live 槽；
		// 'd 缩约的居住主张是反事实内容，同样不进。
		{"I live in Hangzhou", "live"},
		{"i'd live in hangzhou", ""},
		// AMC P3 评审 round-10 R10-A（wf_a37fb23c-68f R9-VE-OVERGARD/
		// R9-REG-1，3/3S）：'ve 完成体与 't 否定是事实居住形态（非模态）——
		// round-9 缩略臂收窄为 'll/'d，两者照常进 live 槽治理。
		{"I've lived in Boston for 10 years", "live"},
		{"I don't live in Paris anymore", "live"},
		// round-10 R10-C（wf_a37fb23c-68f R9-GAP-2，
		// r9dim-movedto-branch-bypasses-modal-guard，3/3S）：无模态的第三方
		// whether 内容（she lives in…）与第三方搬迁内容（moved to/搬到）
		// 头段含第三方代词，同样不钉 live 槽。
		{"I found out whether she lives in Boston", ""},
		{"I found out if she moved to Paris", ""},
		{"我打听她是不是搬到上海了", ""},
		// round-10 冻结残余 (r-1)：无完美副词的 'd+过去分词（i'd lived）
		// 形态上与 would 不可区分，保守归反事实守卫——不进 live 槽。
		{"i'd lived in boston for 5 years", ""},
		// AMC P3 评审 round-11（wf_131bb935-690 R10-A-MODAL-VE-ESCAPE/
		// R10-VE-T-MODAL-NEGATION，3/3S）：模态黏着 've / 否定模态 n't
		// 同样是反事实头——不钉 live 槽。
		{"i could've lived in boston", ""},
		{"i wouldn't live in tokyo", ""},
		// round-11（wf_131bb935-690 R10-C-KIN-HEAD/R10-C-CLITIC-S，
		// 3/3S）：领属/亲属/第三人称黏着头段（my dad、his parents、
		// their family、she's、我爸）陈述的是他人居住——不钉用户槽。
		{"my dad lives in boston", ""},
		{"she's lived in boston for years", ""},
		{"his parents live in berlin", ""},
		{"their family lives in boston", ""},
		{"我爸住在上海", ""},
		// round-11（wf_131bb935-690 R10-D-NEGATED-MOVE，3/3S）：否定/
		// 险些副词头段（never moved/almost moved）陈述未发生事件——
		// 不钉 live 槽。
		{"i never moved to paris", ""},
		{"i almost moved to paris", ""},
		// AMC P3 评审 round-12（wf_5b9a6f48-cfc R11B-CONTRACTED-MODAL-VE-
		// ESCAPE/R11B-VE-ADVERB-INTERVENING-GAP/R11-B-UNCONTRACTED-
		// MODAL-PERFECT，SSS/SRS/SRS）：两层回扫模态治理头段——叠缩
		// 'd've、n't-模态+have、填充副词后的黏着 've 均为反事实头，
		// 不钉 live 槽。
		{"i'd've lived in boston", ""},
		{"we'd've moved to boston", ""},
		{"i wouldn't have lived in lyon", ""},
		{"i could've just moved to boston", ""},
		// round-12（R11D-NEARLY-SYNONYM-GAP，SSS）：险些副词近义词与
		// never/almost 同道——陈述险些事变而非事实迁居。
		{"i nearly moved to paris", ""},
		{"i barely moved to paris", ""},
		{"i hardly moved to paris", ""},
		{"i scarcely moved to paris", ""},
		// round-12（R11-D-CN-NEGATED-MOVE-GAP，SSS）：CN 否定/险些搬迁
		// （差点/险些/几乎/从没/从未）不钉槽；没有/没 冻结 (y)——撒回
		// 语义照常顶替旧槽。
		{"我差点搬到上海", ""},
		{"我险些搬到上海", ""},
		{"我几乎搬到上海", ""},
		{"我从没搬到上海", ""},
		{"我从未搬到上海", ""},
		// round-12（R11-C-KIN-LAO-GAP，SSS）：老头式亲属（老 卡在 我 与
		// 亲属字之间）陈述他人居住不钉用户槽。
		{"我老爸住在上海", ""},
		{"我老妈住在上海", ""},
		{"老哥住在上海", ""},
		// round-12（R11-C-CN-NONKIN-THIRDPARTY，SSS）：CN 非亲属第三方
		// （同事/朋友/老板/邻居）陈述他人居住不钉用户槽；「我邻」前缀
		// 式命中连「我邻居…居住在」的 居 字切割一并兜住。
		{"我同事住在上海", ""},
		{"我邻居住在天津", ""},
		// round-12 冻结残余：(w) 拼写式肯定模态与 "would not" 维持头端
		// 毗邻语义下的槽治理（陪审团 RRR 裁断 R11-B-SPELLED-OUT-
		// MODAL-GAP）；can't/don't 家族不入模态守卫，真话撒回照旧顶替。
		{"i could have lived in boston", "live"},
		{"i would not live in tokyo", "live"},
		{"i can't live in paris anymore", "live"},
		// AMC P3 评审 round-13（wf_e6c15fda-687，5 确认 2 击杀）：
		// R13-A have 链判定吞填充副词（R12A-TIER2-FILLER-GAP +
		// R12-F2-NTMODAL-FILLER-HAVE-ADJACENCY，双维 3/3S×2）——
		// 「i wouldn't just/even have lived…」回归反事实守卫。
		{"i wouldn't just have lived in lyon", ""},
		{"i wouldn't definitely even have lived in lyon", ""},
		// 冻结（陪审 RRR/(bb)）：拼写式肯定+垫副词、'd 缩约+拼写 have
		// 均是头端毗邻机制级同业——维持槽治理不守卫。
		{"i could just have lived in lyon", "live"},
		{"i'd have lived in lyon", "live"},
		// R13-B：的-领属第三方（R12-F1-DE-POSSESSIVE-THIRDPARTY-
		// ESCAPE，major，2S+3S）——的 插在 我 与名词之间不再出漏。
		{"我的同事住在上海", ""},
		{"我的邻居居住在天津", ""},
		// R13-C：差一点（R12-F2-DIAN-YIDIAN-NEAR-EVENT-ESCAPE，3/3S）——
		// 一 插在 差 与 点 之间的险些变体同样不钉槽。
		{"我差一点就搬到上海了", ""},
		// R13-D：裸条件头守卫（R12-F1-CN-ORPHAN-CONDITION-LIVE-SLOT，
		// major，3/3S）——无就地结果标记的条件原子不钉 live 槽。
		{"如果我搬到上海", ""},
		{"假如我搬去北京", ""},
		// AMC P3 评审 round-14（wf_2bb17655-6c2 + wf_aad78a18-36d，6 确认
		// 0 击杀）：R14-A EN 条件标记 " if " 入头段守卫（R13V-F1 +
		// R13-DIM-EN-ORPHAN-IF-LIVE-SLOT，双维 3/3S×2）——孤儿 EN 条件
		// 原子不再钉 live 槽。
		{"if i moved to shanghai", ""},
		{"if i live in shanghai", ""},
		{"what if i moved to shanghai", ""},
		// R14-B（R13V-F2 R/S/S + R13-DIM-CN-INFIX R/S/S）：的/们/老-infix
		// 形态收口——的-kin 整族、们-kin、们-非亲属、老-非亲属均不钉槽。
		{"我的妈妈住在上海", ""},
		{"我的爸爸搬到北京", ""},
		{"我的爷爷居住在深圳", ""},
		{"我的老公搬去了广州", ""},
		{"我的老同事住在上海", ""},
		{"我们的妈妈住在上海", ""},
		{"我们的同事住在上海", ""},
		{"我们的邻居住在天津", ""},
		// R14-C（R13-ORPHAN-COND-NONRESIDENCE-SLOT + R13-ADJ-ORPHAN-
		// CONDITION-FAVORITE-JOB-PHONE，双维 3/3S×2）：favorite/job/
		// phone/like/name 分支接条件头检查——条件头一律不钉任何槽。
		{"如果我最喜欢的颜色是红色", ""},
		{"如果看腻了，我最喜欢的颜色换成绿色", ""},
		{"if i get bored, my favorite color is green", ""},
		{"如果我换工作", ""},
		{"如果我换手机号", ""},
		{"如果我叫王伟", ""},
		{"if pressed, i like tea", ""},
		// 正向护卫：检查域是关键词前的头段——事实头 + 条件尾照常钉槽。
		{"My favorite color is red", "favorite:color"},
		{"我最喜欢的颜色是蓝色，如果看腻了就换成绿色", "favorite:颜色"},
		{"我换了手机号，如果旧号有人找就告诉我", "phone"},
		{"我搬到上海了，如果不喜欢就搬回来", "live"},
		{"我叫王伟", "name"},
		// 世界闭集尾注记 (ee)：除非/万一 等表外条件标记刻意不收——孤儿
		// 原子按 (z)/(aa) 族头部毗邻奇偶照旧钉槽。
		{"除非我搬到上海", "live"},
	}
	for _, tc := range cases {
		if got := PreferenceSlotKey(tc.stmt); got != tc.want {
			t.Errorf("PreferenceSlotKey(%q) = %q, want %q", tc.stmt, got, tc.want)
		}
	}
}

// TestHasPreferenceUpdateCue_EvalExt covers 不喜欢了/没感觉/改为 added by
// AMC C3-A Q7c (existing cues remain covered by older tests).
func TestHasPreferenceUpdateCue_EvalExt(t *testing.T) {
	t.Parallel()
	cases := []struct {
		stmt string
		want bool
	}{
		{"我现在不喜欢蓝色了", true},
		{"我对咖啡没感觉", true},
		{"我的最爱改为红茶", true},
		{"最喜欢改成乌龙茶", true},
		{"换成冰美式了", true},
		{"I prefer tea now", true},
		{"我喜欢茉莉花茶", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := HasPreferenceUpdateCue(tc.stmt); got != tc.want {
			t.Errorf("HasPreferenceUpdateCue(%q) = %v, want %v", tc.stmt, got, tc.want)
		}
	}
}

// TestLooksLikeHealthIdentityStatement covers AMC P3 / E3：健康/家庭长期
// 状态谓词命中；一次性事件句、普通偏好句不命中。
func TestLooksLikeHealthIdentityStatement(t *testing.T) {
	t.Parallel()
	cases := []struct {
		stmt string
		want bool
	}{
		{"我患有糖尿病", true},
		{"我对青霉素过敏", true},
		{"确诊高血压已经一年了", true},
		{"我父亲去世那年我非常难过", true},
		{"她丧偶多年一直独居", true},
		{"我离异后独自居住在这套老房子里", true},
		{"她怀孕五个月了", true},
		{"我长期失眠，需要靠助眠药入睡", true},
		{"I'm allergic to peanuts", true},
		{"I take metformin every morning", true},
		{"she was widowed last year", true},
		{"he lives alone in the suburbs", true},
		{"my wife is pregnant", true},
		{"我昨天去公园跑了五公里", false},
		{"他很喜欢吃辣", false},
		{"那家医院的环境不错", false},
		{"今天天气真好", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := LooksLikeHealthIdentityStatement(tc.stmt); got != tc.want {
			t.Errorf("LooksLikeHealthIdentityStatement(%q) = %v, want %v", tc.stmt, got, tc.want)
		}
	}
}

// TestLooksLikeHealthIdentityStatement_C7Guards covers AMC P3 评审 C7：
// 动词短语必须带限定宾语——裸 "lost my keys"/"i take the bus" 是日常事件
// 不是长期状态；只有 kin/med 宾语才命中 evergreen。
func TestLooksLikeHealthIdentityStatement_C7Guards(t *testing.T) {
	t.Parallel()
	cases := []struct {
		stmt string
		want bool
	}{
		// 误伤面（此前裸 "lost my "/"i take " 命中）
		{"i lost my keys yesterday", false},
		{"i lost my wallet on the metro", false},
		{"i take the bus to work", false},
		{"i take two sugars in my coffee", false},
		{"i'm taking the day off", false},
		// 命中面：kin / med 宾语
		{"i lost my father last year", true},
		{"i lost my wife in march", true},
		{"lost my husband", true},
		{"i lost my grandmother last winter", true},
		{"i take insulin every morning", true},
		{"i'm taking vitamins", true},
		{"i take blood pressure medication", true},
		// AMC P3 评审 round-3 R2-C7-2：复数亲属同属 "lost my <kin>" 类
		// （"parents" 早收而 "children" 缺位是词表非对称）。
		{"i lost my children in the fire", true},
		{"i lost my kids last year", true},
		{"i lost my grandparents", true},
		{"i lost my siblings in the accident", true},
		// AMC P3 评审 round-3 R2-C7-1：Han↔latin 字类切换分词——混写词条
		// 命中 CN 词表（"维生素c" → 维生素/c）。
		{"i take 维生素c daily", true},
		{"i'm taking 维生素c", true},
		{"i take 胰岛素 every morning", true},
		// AMC P3 评审 round-4 G7：单字符 latin 碎片（"q10" 的 q）不占 3 词
		// 窗口槽位——混写词条后的真实药名不再被挤出窗口。
		{"i take 辅酶q10 and 降压药", true},
		{"i take 益生菌b12 and 降糖药", true},
		// AMC P3 评审 round-4 G8：复数亲属补全——brothers/sisters/uncles/
		// aunts 等复数丧亲同属长期家庭状态。
		{"i lost my brothers in the fire", true},
		{"i lost my sisters last year", true},
		{"i lost my mothers", true},
		{"i lost my fathers", true},
		{"i lost my husbands", true},
		{"i lost my wives", true},
		{"i lost my two uncles", true},
		{"i lost my aunts", true},
		// AMC P3 评审 round-5 F3：grand- 复合词复数补齐（round-4 G8 漏批，
		// 与兄弟项 fathers/mothers 同性态对称）。
		{"i lost my grandfathers", true},
		{"i lost my grandmothers", true},
		// AMC P3 评审 round-6（wf_4a116bcd-373 P3R5-FACTKIND-GRANDCHILD-GAP）：
		// 孙辈词条补齐——词表有 grandparents 而孙辈全缺，丧孙不被识别为
		// 家庭长期状态。
		{"i lost my grandchildren", true},
		{"i lost my grandson", true},
		{"i lost my granddaughter", true},
		// 单字符碎片不占位后，第三槽轮到普通词——护卫负例仍不命中。
		{"i take 钙片d3 with water", false},
	}
	for _, tc := range cases {
		if got := LooksLikeHealthIdentityStatement(tc.stmt); got != tc.want {
			t.Errorf("LooksLikeHealthIdentityStatement(%q) = %v, want %v", tc.stmt, got, tc.want)
		}
	}
}

// TestCanonicalizeFactKind_HealthRoutesToUserIdentity pins AMC P3 / E3:
// statement 启发式优先于 LLM 标签——健康长期状态即使被标成 event/
// preference 也必须升入 user_identity（evergreen），普通事件不受影响。
func TestCanonicalizeFactKind_HealthRoutesToUserIdentity(t *testing.T) {
	t.Parallel()
	cases := []struct {
		kind, stmt string
		want       string
	}{
		{"event", "我患有糖尿病", "user_identity"},
		{"", "我对青霉素过敏", "user_identity"},
		{"preference", "I'm allergic to peanuts", "user_identity"},
		{"general", "我离异后独自居住", "user_identity"},
		{"event", "我昨天去爬了山", "event"},
		{"fact", "今天天气真好", "fact"},
	}
	for _, tc := range cases {
		if got := CanonicalizeFactKind(tc.kind, tc.stmt); got != tc.want {
			t.Errorf("CanonicalizeFactKind(%q, %q) = %q, want %q", tc.kind, tc.stmt, got, tc.want)
		}
	}
}

// TestIsHypotheticalStatement_Round4G1 covers AMC P3 评审 round-4 G1：EN
// 「if」必须过嵌入式问句守卫——"asked/wonder/remember if …" = whether，是
// 事实转述；裸字串判定 + 巧合 then/would 会把真实事实整句判假设而丢失。
func TestIsHypotheticalStatement_Round4G1(t *testing.T) {
	t.Parallel()
	cases := []struct {
		stmt string
		want bool
	}{
		{"I asked if she was coming. Then I walked home.", false},
		{"I wonder if I can finish. I'll run 10 km today.", false},
		{"I don't remember if I locked the door. I'll check tonight.", false},
		// 对照：真条件句照常判假设。
		{"If it rains then I will stay home.", true},
		{"If the price drops, I'll buy it.", true},
		{"If the gym opens I'll go every day.", true},
		// AMC P3 评审 round-5 F6：裸助动词 will 同样是结果标记（修复前
		// 这些整句逃出剥离与 supersede 封锁）。
		{"If the price drops, I will buy it.", true},
		{"If the gym opens I will go every day.", true},
		{"If my knee heals I will run 10000 steps.", true},
		// AMC P3 评审 round-6（wf_4a116bcd-373 P3R5-HYPO-1）：嵌入式问句
		// 扫描收窄当前从句 + 动词词边界——上一句的 tell/ask/task 不再
		// 缴械句界后的从句首条件。
		{"i'll tell you tomorrow. if it works i will live in tokyo", true},
		{"after the task. if it works i will run 10 km", true},
		// round-6 P3R5-HYPO-2：joined 小写 EN 原子整句判假设——英文句号
		// 边界负责在 Strip 阶段救回事实尾句。
		{"if it rains i will stay home tomorrow. i walked 8000 steps today.", true},
		// AMC P3 评审 round-7（wf_ff08a315-e85）：
		// R7-B 三句体 EN「if. will-结论. 真实观察.」——整句假设，交由
		// closedPairSeen 后置闭合救回观察尾句。
		{"if it rains. i will stay home. i walked 8000 steps today.", true},
		// R7-C：逗号不再是缴械扫描边界——跨逗号报告式问句由管辖动词
		// 武装（whether-report 与模态巧合也不判假设）。
		{"i asked her, if she would come.", false},
		{"i asked her yesterday, if she will join us for dinner", false},
		// R7-C：惊叹拼接句的跨句动词同样缴械——'!' 入行界集。
		{"i'll tell you tomorrow! if it works i will live in tokyo", true},
		// R7-D：主语省略的句首 Will 不再逃出门禁（条件后置同款）。
		{"will run 10000 steps tomorrow, if it works", true},
		// R7-E：进行态 telling 回列嵌入式问句动词（子串时代曾命中，
		// 词边界化时遗漏的回归）。
		{"i keep telling her if she will come to my party", false},
		// AMC P3 评审 round-8（wf_e31b6230-ede R7-HYPO-FOUNDOUT，3/3S）：
		// find out 的最高频过去式 found out 同形态补齐——「I found out if
		// she was coming. Then I walked 8000 steps home.」的 whether 转述
		// 不再被 then 巧合判成假设整剔（与 asked 孪生平权）。
		{"I found out if she was coming. Then I walked 8000 steps home.", false},
		{"I found out if the package arrived yesterday", false},
		// AMC P3 评审 round-9（wf_8826035b-de6 R9-WOULD-CONTRACTION-D，3/3S）：
		// would 的缩约 'd 同形态进全部门禁——「i'd live in tokyo if i got
		// the job」不再因缩约形式逃出假设判定。
		{"i'd live in tokyo if i got the job", true},
		// AMC P3 评审 round-10 R10-B（wf_a37fb23c-68f R9-D-HAD-COLLISION/
		// R9-DIM-NUMDIGEST-2，3/3S）：完美副词强解 had 义——「i'd already
		// walked 8000 steps」是事实过去完成体，不再被 'd 门禁误判假设。
		{"if it rains. i'd already walked 8000 steps by noon.", false},
		// AMC P3 评审 round-11（wf_131bb935-690 r10b-adverb-baseverb/
		// R10-B-NEVER-EVER-HAD，全 3/3S）：never/ever/just 与 would 兼容，
		// 不再是 had 强解副词——had 义须「强解副词（already/recently/
		// yet）+ 分词形动词」双条件成立。「i'd never live…」「i'd never
		// run…」回归反事实判定。
		{"i'd never live in tokyo, if you paid me", true},
		{"if it rained, i'd never run 8000 steps", true},
		// AMC P3 评审 round-12（wf_5b9a6f48-cfc R11-B-UNCONTRACTED-
		// MODAL-PERFECT，SRS）：黏着否定/完成模态作结果标记——padded
		// " would " 看不见 wouldn't/黏着 've，四道结果门曾全瞎。
		{"if you had paid me. i wouldn't have walked 8000 steps.", true},
		{"if my knee heals, i could've run 8000 steps", true},
	}
	for _, tc := range cases {
		if got := IsHypotheticalStatement(tc.stmt); got != tc.want {
			t.Errorf("IsHypotheticalStatement(%q) = %v, want %v", tc.stmt, got, tc.want)
		}
	}
}

// TestStripEvalHypotheticalClauses covers AMC P3 评审 R2-C6-1：混合句
// 「事实，如果…就…」只剔反事实从句、保留事实前缀；条件后的结果从句
// （含 就/would）同剔；纯假设整体剔除；非假设句恒等。
func TestStripEvalHypotheticalClauses(t *testing.T) {
	t.Parallel()
	cases := []struct {
		stmt string
		want string
	}{
		{"我今天走了8000步，如果状态好明天就走10000步", "我今天走了8000步"},
		{"如果我练出毛病就少跑2000步", ""},
		{"如果明天下雨，我就不跑10公里", ""},
		{"if I trained harder, I would run 8000 steps", ""},
		// 条件出现之前的从句保留事实面——「我七点就起床」的 就 是习惯副
		// 词，不是结果标记。
		{"我七点就起床了，如果明天下雨就取消晨跑", "我七点就起床了"},
		{"我住在杭州", "我住在杭州"},
		{"我喜欢跑步，今天跑了5公里", "我喜欢跑步，今天跑了5公里"},
		// AMC P3 评审 round-4 G3a：条件后的结果作用域不限于带结果标记的
		// 从句——「改做30分钟瑜伽」无 就/则/便 仍是反事实的一部分。
		{"如果明天下雨，我就不跑10公里，改做30分钟瑜伽", ""},
		{"如果项目顺利，我明年就涨薪到35000，每月能存20000", ""},
		// round-4 G3b：条件后置的反事实头（would 在前）同剔。
		{"i would run 10000 steps, if my knee healed", ""},
		// round-4 G2：F7 合回的整原子在句级重拆——双闭合条件句（自带
		// 条件+结果标记）之后的事实完成体观察句属于真实观测，救回。
		{"如果明天下雨我就不去了。我就走了8000步。", "我就走了8000步"},
		// 对照（round-3 F6-3 评审 0/3 维持剔除）：条件从句未自带结果
		// 标记时，其后的 就 句仍是反事实结果，不救回。
		{"如果明天下雨。我就走5000步了。", ""},
		// round-4 G1：嵌入式问句（asked if…）不是条件——整句不判假设，
		// 恒等保留（修复前条件+then 巧合会剔掉前半事实）。
		{"i asked if she was coming, then i walked home", "i asked if she was coming, then i walked home"},
		// round-4 G2 句级重拆：纯反事实合并原子整体剔除（无事实尾）。
		{"如果明天下雨。我就不跑10公里了。", ""},
		// 已记录残差不修（F6-2）：无逗号混合句不过假设联合判定，恒等
		// 保留——数值仍可能落序列，文档化接受。
		{"我明天要走10000步如果状态好", "我明天要走10000步如果状态好"},
		// AMC P3 评审 round-5 F5：逗号连写的「同 if 作用域第二结果句」
		// 不是事实观测——形态与真实观测全同，救回通道限定硬句界（。；;）
		// 前导，整句仅留 ""。
		{"如果明天下雨我就不去晨跑了，我就在家做3组俯卧撑了", ""},
		{"要是周末加班我就不能去爬山了，我就在家跑20公里了", ""},
		// round-5 F6：裸 will 的 EN 条件句同样整体剔除。
		{"if the price drops, i will buy it", ""},
		{"if my knee heals i will run 10000 steps", ""},
		// AMC P3 评审 round-6 P3R5-HYPO-2：EN joined 原子按英文句号重拆——
		// 条件对（if…will）自带结果标记，硬句界后的真实计量观察救回。
		{"if it rains i will stay home tomorrow. i walked 8000 steps today.", "i walked 8000 steps today"},
		// round-6 P3R5-HYPO-3：条件后置的反事实头（裸 will）同剔。
		{"i will run 8000 steps tomorrow, if my knee heals", ""},
		{"i will live in tokyo, if my visa is approved", ""},
		// 硬句界后仍为反事实的第二结果句照丢（will 引导不救）。
		{"if the price drops. i will buy it.", ""},
		// 数字夹持 '.' 不是边界——3.5 不碎句。
		{"i ran 3.5km today. if it rains i will stay home.", "i ran 3.5km today"},
		// AMC P3 评审 round-7（wf_ff08a315-e85 R6-DIM-1）：裸 if 句 + will
		// 结论句 + 真实观察句的三句体——结论句闭合条件对（closedPairSeen
		// 后置记位），真实观察尾句救回。
		{"if it rains. i will stay home. i walked 8000 steps today.", "i walked 8000 steps today"},
		{"如果明天下雨。我就不跑10公里了。我就走了8000步。", "我就走了8000步"},
		// R7-C：跨逗号 whether 转述整句恒等（逗号不再截缴械扫描）。
		{"i asked her, if she would come.", "i asked her, if she would come."},
		// R7-D：主语省略句首 Will 的条件后置反事实整剔。
		{"will run 10000 steps tomorrow, if my knee heals.", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := StripEvalHypotheticalClauses(tc.stmt); got != tc.want {
			t.Errorf("StripEvalHypotheticalClauses(%q) = %q, want %q", tc.stmt, got, tc.want)
		}
	}
}

// TestMergeEvalHypotheticalAtoms covers AMC P3 评审 R2-C6-2：原子化按句终
// 标点切分会把条件标记剥到上一枚——结果句（就/则/便/then 起头）与前枚
// 条件句（含 如果/if）合回整原子，整原子假设守卫才能在三条派生链上统一
// 拦截。无条件的起头句、非结果句不合并。
func TestMergeEvalHypotheticalAtoms(t *testing.T) {
	t.Parallel()
	cases := []struct {
		atoms []string
		want  []string
	}{
		{[]string{"如果明天下雨。", "我就不跑10公里了。"}, []string{"如果明天下雨。我就不跑10公里了。"}},
		{[]string{"If it rains.", "Then I will stay home."}, []string{"If it rains.Then I will stay home."}},
		// 第三枚非结果句不并入。
		{[]string{"如果明天下雨。", "我就取消晨跑。", "我继续上班。"}, []string{"如果明天下雨。我就取消晨跑。", "我继续上班。"}},
		// 前枚无条件标记 → 「就」起头也是事实句，不合并。
		{[]string{"他喜欢跑步。", "就要坚持。"}, []string{"他喜欢跑步。", "就要坚持。"}},
		{[]string{"我住在杭州。", "我喜欢蓝色。"}, []string{"我住在杭州。", "我喜欢蓝色。"}},
		// R2-C6-2 定向收紧：头窗外（>3 字符）的 就 是日常副词——条件无关的
		// 事实句不得被合并进假设原子而丢序列/档案（「我今天就走了8000步」
		// 是真实观测）。
		{[]string{"如果明天下雨。", "我今天就走了8000步。"}, []string{"如果明天下雨。", "我今天就走了8000步。"}},
		// AMC P3 评审 round-4 G1：EN 嵌入式问句（asked/wonder if）不是
		// 条件——即使下一枚以 then/'ll 起头也不合并，两枚事实原子各存。
		{[]string{"I asked if she was coming.", "Then I walked 8000 steps home."}, []string{"I asked if she was coming.", "Then I walked 8000 steps home."}},
		{[]string{"I wonder if I can finish.", "I'll run 10 km today."}, []string{"I wonder if I can finish.", "I'll run 10 km today."}},
		// AMC P3 评审 round-6（wf_4a116bcd-373 will-lead-no-merge）：裸 will
		// 结果句与条件句合回整原子——两枚分立时 will 句被单收，落出幻影
		// 数值序列。
		{[]string{"If my knee heals. ", "I will run 10000 steps."}, []string{"If my knee heals. I will run 10000 steps."}},
		// 对照：前枚无条件标记 → will 起头是事实句，不合并。
		{[]string{"My knee hurts. ", "I will rest today."}, []string{"My knee hurts. ", "I will rest today."}},
		// AMC P3 评审 round-7（wf_ff08a315-e85 P3R6-HYPO-1）：从句中段的
		// 日常将来意愿（and i will …）不是结果头——事实原子不得胶上前枚
		// 条件原子（胶合会把 8000 观察随反事实整剔）。
		{[]string{"If it rains tomorrow. ", "I walked 8000 steps today and i will walk 10000 tomorrow."}, []string{"If it rains tomorrow. ", "I walked 8000 steps today and i will walk 10000 tomorrow."}},
		// AMC P3 评审 round-8（wf_e31b6230-ede R7-HYPO-LL-GLUE，3/3S）：
		// will 孪生钉的对照组——"'ll" 与 "would" 同等收窄头窗后，从句中段
		// 的缩略/过去将来意愿同样不再是结果头，胶合-驱逐机制对三个日常
		// 将来模态对称关闭。
		{[]string{"If it rains tomorrow. ", "I walked 8000 steps today and i'll walk 10000 tomorrow."}, []string{"If it rains tomorrow. ", "I walked 8000 steps today and i'll walk 10000 tomorrow."}},
		{[]string{"If it rains tomorrow. ", "I walked 8000 steps today and i would walk 10000 tomorrow."}, []string{"If it rains tomorrow. ", "I walked 8000 steps today and i would walk 10000 tomorrow."}},
		// AMC P3 评审 round-12（wf_5b9a6f48-cfc R11-B-UNCONTRACTED-
		// MODAL-PERFECT，SRS）：黏着否定模态结果原子与条件原子合回整体
		// ——分列时 {walk,8000} 幻影序列照播，胶合后整剔。
		{[]string{"If you had paid me. ", "I wouldn't have walked 8000 steps."}, []string{"If you had paid me. I wouldn't have walked 8000 steps."}},
		{nil, nil},
	}
	for i, tc := range cases {
		got := MergeEvalHypotheticalAtoms(tc.atoms)
		if len(got) != len(tc.want) {
			t.Fatalf("case %d: len=%d want %d (%v)", i, len(got), len(tc.want), got)
		}
		for j := range got {
			if got[j] != tc.want[j] {
				t.Errorf("case %d atom[%d] = %q, want %q", i, j, got[j], tc.want[j])
			}
		}
	}
}
