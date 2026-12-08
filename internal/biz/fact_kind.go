package biz

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	likeStatementRe     = regexp.MustCompile(`(?i)\b(?:i\s+)?(?:like|love|prefer|hate|enjoy|dislike)s?\s+`)
	favoriteStatementRe = regexp.MustCompile(`(?i)\b(?:my\s+)?favou?rite\s+\w+\s+(?:is|was|are)\s+`)
	liveStatementRe     = regexp.MustCompile(`(?i)\b(?:i\s+)?(?:live|lives|lived)\s+(?:in|at)\s+`)
	// evalModalPrefixRe: a modal auxiliary immediately before the slot verb
	// means the matched statement asserts nothing about the USER — the verb
	// belongs to a counterfactual or a third-person whether-complement
	// ("i found out if she would live in Boston"). The slot must NOT be
	// claimed from such a body (AMC P3 评审 round-9 wf_8826035b-de6
	// R9-F1/R9-1，3/3S)：R8-B 让 whether 转述恒等保留后，内容里的
	// "would live in" 被主语自由的 liveStatementRe 吸进 live 槽，墓碑真实
	// 住址。模态前缀守卫要求槽位匹配由「未受模态包裹」的动词发起。
	// AMC P3 评审 round-11（wf_131bb935-690 R10-A-MODAL-VE-ESCAPE +
	// R10-VE-T-MODAL-NEGATION，3/3S）：模态黏着形态补臂——
	// (would|could|should|…)'ve 是反事实模态完成（"i could've lived in
	// boston"），(wouldn|couldn|shouldn|mustn|won|shan)'t 是否定模态
	// （"i wouldn't live in tokyo"），round-10 收窄后曾逃出守卫重墓碑
	// 真实住址。注意 "won't live in X anymore" 类将来搬离主张随守卫丢
	// 槽（保守向：真实搬迁陈述承载治理，冻结残余 u）。
	evalModalPrefixRe = regexp.MustCompile(`(?i)(?:would|will|could|might|should|shall|may|must|ought|wanna|gonna)\s+$|(?i)'(?:ll|d)\s*$|(?i)(?:would|could|should|might|may|must|shall|will)'ve\s*$|(?i)(?:wouldn|couldn|shouldn|mustn|won|shan)'t\s*$`)
	// evalPerfectAdverbFillers / evalHadForcingAdverbs / evalIrregularParticiples:
	// 'd 的 had/would 双解依据。'd 仅在「出现过 had-强解副词（already/
	// recently/yet）且其后动词为过去分词形态」时读作 had（事实过去完
	// 成）；never/ever/just 与 would 完全兼容（"would never walk" 合法、
	// "had never walk" 非法），只作填充副词消费不触 had 义（AMC P3 评审
	// round-11，wf_131bb935-690 r10b-adverb-baseverb/R10-V-1/
	// R10-HAD-ADVERB-NO-PARTICIPLE/R10-B-NEVER-EVER-HAD，全 3/3S：
	// round-10 只看副词不看动词形，"i'd never live in tokyo, if you
	// paid me" 逃出假设门禁墓碑真实住址）。
	evalPerfectAdverbFillers = map[string]bool{
		"already": true, "just": true, "never": true,
		"ever": true, "yet": true, "recently": true,
	}
	evalHadForcingAdverbs = map[string]bool{
		"already": true, "recently": true, "yet": true,
	}
	// evalIrregularParticiples: -ed/-en 之外的常见不规则过去分词。表外
	// 形态保守归 would（over-strip 事实，冻结残余 t）。
	evalIrregularParticiples = map[string]bool{
		"run": true, "gone": true, "done": true, "been": true, "come": true,
		"become": true, "eaten": true, "seen": true, "written": true,
		"taken": true, "given": true, "begun": true, "won": true, "driven": true,
		"fallen": true, "forgotten": true, "hidden": true, "risen": true,
		"spoken": true, "stolen": true, "told": true, "sold": true, "felt": true,
		"found": true, "got": true, "gotten": true, "held": true, "kept": true,
		"left": true, "lost": true, "made": true, "met": true, "paid": true,
		"put": true, "read": true, "said": true, "sent": true, "set": true,
		"spent": true, "stood": true, "taught": true, "thought": true,
		"understood": true, "bought": true, "brought": true, "caught": true,
		"heard": true, "known": true, "learned": true, "built": true,
		"broken": true, "shown": true, "thrown": true, "worn": true,
		"sung": true, "swum": true, "drunk": true, "grown": true,
	}
	nameStatementRe   = regexp.MustCompile(`(?i)\b(?:my name is|i am called)\s+`)
	chineseFavoriteRe = regexp.MustCompile(`最喜欢的([^是为改换变，。,\s]{1,12})(?:是|为|改成|换成|改为|变成|变为)`)
)

// CanonicalizeFactKind maps extractor / tool kinds onto the remember-tool
// vocabulary so identity facts are not split across preference / profile /
// user_identity / domain_knowledge. Statement heuristics override a wrong
// LLM label (e.g. 工号 tagged as preference) and fill vague kinds
// (general/fact/event) from the statement itself.
func CanonicalizeFactKind(kind, statement string) string {
	if LooksLikeUserIdentityStatement(statement) {
		return "user_identity"
	}
	// AMC P3 / E3：健康/家庭长期状态升入 user_identity（evergreen），
	// 挂在名牌身份之后、LLM 标签映射之前——statement 启发式优先于错标。
	if LooksLikeHealthIdentityStatement(statement) {
		return "user_identity"
	}
	mapped := mapFactKindToken(kind)
	if vagueFactKind(mapped) {
		if LooksLikePreferenceStatement(statement) {
			return "preference"
		}
		if LooksLikeConstraintStatement(statement) {
			return "constraint"
		}
	}
	return mapped
}

func mapFactKindToken(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "identity", "user_identity":
		return "user_identity"
	case "preference", "user_preference", "profile":
		return "preference"
	case "constraint":
		return "constraint"
	case "instruction", "agent_instruction":
		return "agent_instruction"
	case "domain_knowledge":
		return "domain_knowledge"
	case "note":
		// D3 记忆分域：笔记（workbench 迁移/用户记事）是显式一等 kind，
		// 恒等保留——不进 user_identity 启发式（Canonicalize 的 identity/
		// health 判定在前，但笔记走 UpsertFactRow 直写不经过 canonicalize）。
		return "note"
	case FactKindCodeFix, FactKindCodeFeature, FactKindCodePitfall, FactKindCodeArchitecture,
		FactKindVisualObs, FactKindVisualEntity, FactKindMediaTranscript:
		return strings.ToLower(strings.TrimSpace(kind))
	default:
		k := strings.ToLower(strings.TrimSpace(kind))
		if k == "" {
			return "general"
		}
		return k
	}
}

func vagueFactKind(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "", "general", "fact", "event", "knowledge":
		return true
	default:
		return false
	}
}

// LooksLikeUserIdentityStatement reports stable user-identity statements
// (employee id, name, role) that must not be stored as preference.
func LooksLikeUserIdentityStatement(statement string) bool {
	s := strings.ToLower(strings.TrimSpace(statement))
	if s == "" {
		return false
	}
	for _, p := range []string{"工号", "我叫", "负责", "employee id", "employee number", "my name is", "i am called"} {
		if strings.Contains(s, p) {
			return true
		}
	}
	return nameStatementRe.MatchString(s)
}

// LooksLikeHealthIdentityStatement reports durable health/family-status
// statements (AMC P3 / E3 背景健康关怀). 「我患有糖尿病/我对青霉素过敏/
// 我离异独居」这类事实是用户长期状态而非一次性事件：浅分类为 event 会
// 随时间衰减、在关怀类提问时权重沉底。归入 user_identity 后与身份事实
// 同列（evergreen 不衰减、importance 随 kind 同档）。
// 词表只收状态谓词（患有/确诊/在服用/过敏/丧偶/离异/独居/怀孕），不收
// 病情名词本身——「今天胃疼」是事件不是状态。代价接受：个别误伤句获得
// evergreen，代价远小于健康事实沉底。
func LooksLikeHealthIdentityStatement(statement string) bool {
	s := strings.ToLower(strings.TrimSpace(statement))
	if s == "" {
		return false
	}
	for _, p := range []string{
		"患有", "确诊", "长期服用", "长期服药", "在服用", "在服药",
		"过敏", "丧偶", "丧亲", "去世", "过世", "离异", "独居",
		"独自居住", "独自生活", "怀孕", "哺乳期", "慢阻肺", "哮喘史",
		"残疾", "抑郁症", "焦虑症", "长期失眠", "失眠症",
		"diabetic", "diabetes", "asthma", "allergic", "allergy",
		"on medication", "widowed", "divorced", "live alone",
		"lives alone", "living alone", "pregnant", "chronic", "disabled",
		"passed away", "insomnia",
	} {
		if strings.Contains(s, p) {
			return true
		}
	}
	// AMC P3 评审 C7：动词短语必须带限定宾语——裸 "lost my " 会误伤
	// "lost my keys"，裸 "i take " 会误伤 "i take the bus"。宾语窗口取
	// 动词后最多 3 个词（"lost my elderly father"/"blood pressure
	// medication"），命中 kin/med 词才算长期状态。
	if anyHealthWord(healthObjectWords(s, "lost my "), healthKinWords) {
		return true
	}
	for _, m := range []string{"i take ", "i'm taking"} {
		if anyHealthWord(healthObjectWords(s, m), healthMedWords) {
			return true
		}
	}
	if strings.Contains(s, "i have diabetes") || strings.Contains(s, "i have asthma") {
		return true
	}
	return false
}

// healthKinWords: kin nouns making "lost my <kin>" a durable family status.
// 单复数并收（parents 在列后 children/sons/… 缺位 asymmetric——AMC P3 评审
// R2-C7-2：复数亲属丧亲同样是长期家庭状态）。AMC P3 评审 round-4 G8 补全
// 剩余复数：brothers/sisters/mothers/fathers/husbands/wives/uncles/aunts。
var healthKinWords = map[string]bool{
	"father": true, "mother": true, "parent": true, "parents": true,
	"fathers": true, "mothers": true,
	"husband": true, "wife": true, "spouse": true, "spouses": true,
	"husbands": true, "wives": true,
	"partner": true, "partners": true,
	"son": true, "sons": true, "daughter": true, "daughters": true,
	"child": true, "children": true, "kid": true, "kids": true,
	"brother": true, "sister": true, "sibling": true, "siblings": true,
	"brothers": true, "sisters": true,
	"grandfather": true, "grandmother": true, "grandparent": true, "grandparents": true,
	// AMC P3 评审 round-5 F3：grand- 复合词复数补齐（round-4 G8 漏批）——
	// 「i lost my grandfathers」与兄弟项 fathers/mothers 同为长期丧亲状态。
	"grandfathers": true, "grandmothers": true,
	// AMC P3 评审 round-6（wf_4a116bcd-373 FACTKIND-GRANDCHILD-GAP）：孙辈
	// 词条——「i lost my grandchildren / grandson / granddaughter」同属
	// 长期丧亲状态。
	"grandchild": true, "grandchildren": true, "grandson": true, "grandsons": true,
	"granddaughter": true, "granddaughters": true,
	"uncle": true, "aunt": true, "uncles": true, "aunts": true,
}

// healthMedWords: medication lexemes making "i take/taking <med>" a durable
// health status (generic pill/dose words + common drug names + CN lexemes).
var healthMedWords = map[string]bool{
	"insulin": true, "aspirin": true, "metformin": true, "statin": true, "statins": true,
	"pill": true, "pills": true, "tablet": true, "tablets": true,
	"medication": true, "medications": true, "medicine": true, "medicines": true,
	"dose": true, "doses": true, "dosage": true, "mg": true,
	"vitamin": true, "vitamins": true, "supplement": true, "supplements": true,
	"antidepressant": true, "antidepressants": true, "antibiotic": true, "antibiotics": true,
	"药": true, "维生素": true, "胰岛素": true, "降压药": true, "降糖药": true,
}

// anyHealthWord reports whether any of the candidate object words is in set.
func anyHealthWord(ws []string, set map[string]bool) bool {
	for _, w := range ws {
		if set[w] {
			return true
		}
	}
	return false
}

// healthObjectWords returns the first up to 3 words (latin letters or Han
// runs) following marker inside lowercased s — the object candidates of a
// health verb phrase. nil when the marker is absent or ends the string.
// AMC P3 评审 R2-C7-1：Han↔latin 字类切换即分词（维生素c → 维生素/c），
// 混写词条才能命中 CN 词表。
func healthObjectWords(s, marker string) []string {
	idx := strings.Index(s, marker)
	if idx < 0 {
		return nil
	}
	rest := strings.TrimLeftFunc(s[idx+len(marker):], unicode.IsSpace)
	var out []string
	var cur []rune
	curClass := 0 // 0 = 空 · 1 = Han · 2 = latin
	flush := func() {
		if len(cur) > 0 {
			// AMC P3 评审 round-4 G7：单字符 latin 碎片（"辅酶q10" 的 q、
			// "维生素c" 的 c）不占宾语窗口槽位——那是混写词条的尾巴不是
			// 宾词。占位会挤出真实药名：「辅酶q10 and 降压药」的 降压药
			// 永远进不了 3 词窗口。
			if !(curClass == 2 && len(cur) == 1) {
				out = append(out, string(cur))
			}
			cur = nil
		}
		curClass = 0
	}
	for _, r := range rest {
		class := 0
		switch {
		case unicode.Is(unicode.Han, r):
			class = 1
		case r >= 'a' && r <= 'z':
			class = 2
		}
		if class == 0 {
			flush()
			if len(out) >= 3 {
				return out
			}
			continue
		}
		if curClass != 0 && class != curClass {
			flush()
		}
		curClass = class
		cur = append(cur, r)
	}
	flush()
	return out
}

// LooksLikeAbsenceMetaStatement reports statements whose content is "the user
// asked X but the system has no record of it" — a conversation meta-observation,
// not a durable fact. Persisting them poisons recall: the absence statement
// outranks the true fact on recency, the model parrots "not found", and the
// reply is saved as yet another absence statement (2026-08-26 domain-B
// regression pollution loop). Genuine negative facts ("原号码已作废") do not
// carry the inquiry marker and are unaffected.
func LooksLikeAbsenceMetaStatement(statement string) bool {
	s := strings.ToLower(strings.TrimSpace(statement))
	if s == "" {
		return false
	}
	inquiry := false
	for _, p := range []string{"用户询问", "用户问", "user asked", "user asks", "user inquired", "the user asked"} {
		if strings.Contains(s, p) {
			inquiry = true
			break
		}
	}
	if !inquiry {
		return false
	}
	for _, p := range []string{
		"暂无", "尚无", "没有相关记录", "无相关记录", "没有记录", "不在记忆", "未找到", "未存储", "没有保存",
		"需要用户提供", "待用户补充", "需要用户补充",
		"no record", "not in memory", "not on file", "don't have", "do not have", "no information", "not stored",
	} {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

// LooksLikePreferenceStatement reports durable likes, favorites, and residence.
func LooksLikePreferenceStatement(statement string) bool {
	s := strings.TrimSpace(statement)
	if s == "" {
		return false
	}
	low := strings.ToLower(s)
	if strings.Contains(low, "喜欢") || strings.Contains(low, "偏好") ||
		strings.Contains(low, "prefer") || strings.Contains(low, "favorite") ||
		strings.Contains(low, "favourite") {
		return true
	}
	return likeStatementRe.MatchString(s) || favoriteStatementRe.MatchString(s) || liveStatementRe.MatchString(s)
}

// LooksLikeConstraintStatement reports explicit rules. "always" alone is not
// a constraint ("I always drink coffee" is a preference/habit). Conditional
// and policy phrasings (如果/每当/只要/规定/规则/whenever/if…then/policy)
// count as constraints (AMC C3-A Q7a).
// AMC C3 修复 #2：原裸字串「若」（若干/若隐若现）与「按照」（按照计划执行 =
// 程序性陈述而非规则）误伤面太大，已移出约束 cue 清单——规则归类的召回
// 服务 G 维度，宁可少收不可把普通句误判为 evergreen 高权重 constraint
// （importance 0.9 会压制真实偏好事实）。
func LooksLikeConstraintStatement(statement string) bool {
	s := strings.ToLower(strings.TrimSpace(statement))
	if s == "" {
		return false
	}
	for _, p := range []string{"必须", "禁止", "不要", "must ", "never ", "do not ", "don't ", "required", "rule:"} {
		if strings.Contains(s, p) {
			return true
		}
	}
	for _, p := range []string{"如果", "每当", "只要", "规定", "规则", "whenever", "policy"} {
		if strings.Contains(s, p) {
			return true
		}
	}
	if strings.Contains(s, "if ") && strings.Contains(s, "then") {
		return true
	}
	return false
}

// evalPastParticipleShaped reports whether word has English past-participle
// morphology: -ed/-en suffix or membership in evalIrregularParticiples.
// Suffix matching is deliberately naive ("red"/"happen" false-positive as
// participle-shaped) — the shape only matters after a had-forcing adverb,
// where "<already|recently|yet> <word>" is overwhelmingly a participle.
func evalPastParticipleShaped(word string) bool {
	if len(word) >= 3 && (strings.HasSuffix(word, "ed") || strings.HasSuffix(word, "en")) {
		return true
	}
	return evalIrregularParticiples[word]
}

// evalHadPerfectShaped reports whether the text after an "'d" contraction
// reads as past perfect ("had …"): a had-forcing adverb (already/recently/
// yet — evalHadForcingAdverbs) must appear in the filler chain AND the first
// non-filler word must be participle-shaped. never/ever/just are consumed
// as fillers but never force "had" — "would never walk" is grammatical,
// "had never walk" is not (AMC P3 评审 round-11，wf_131bb935-690
// r10b-adverb-baseverb/R10-V-1/R10-HAD-ADVERB-NO-PARTICIPLE/
// R10-B-NEVER-EVER-HAD，全 3/3S：round-10 只查紧邻副词不看动词形，
// 「i'd never live in tokyo, if you paid me」被强解成 had 逃出假设门）。
// 表外形态（"i'd just/never/ever + 分词"、未列不规则词）保守归 would
// ——over-strip 事实，冻结残余 (t)。
func evalHadPerfectShaped(rest string) bool {
	rest = strings.TrimLeft(rest, " ")
	sawForcing := false
	for i := 0; i < 4; i++ {
		word, tail, found := strings.Cut(rest, " ")
		word = strings.ToLower(strings.TrimRight(word, ",.;!?'\"()"))
		if word == "" {
			return false
		}
		if evalPerfectAdverbFillers[word] {
			if evalHadForcingAdverbs[word] {
				sawForcing = true
			}
			if !found {
				return false
			}
			rest = strings.TrimLeft(tail, " ")
			continue
		}
		return sawForcing && evalPastParticipleShaped(word)
	}
	return false
}

// evalWouldContractionPresent reports whether s contains an "'d " contraction
// reading as "would" (counterfactual). "'d" is ambiguous EN morphology —
// "i'd run" is would-run, "i'd already run" is had-run (past perfect,
// FACTUAL). Round-9 added bare "'d " to all four outcome gates, which
// stripped factual past-perfect clauses as counterfactual (AMC P3 评审
// round-10，wf_a37fb23c-68f R9-D-HAD-COLLISION/R9-DIM-NUMDIGEST-2，3/3S：
// 「if it rains. i'd already walked 8000 steps by noon.」的 8000 步观察
// 被整剔）。round-11 起 had 义须双条件成立（强解副词 + 分词形动词，见
// evalHadPerfectShaped）；其余 "'d <V>" 形态保守仍归 would（冻结残余
// (r-1)/(t)）。
func evalWouldContractionPresent(s string) bool {
	for at := 0; at+3 <= len(s); at++ {
		j := strings.Index(s[at:], "'d ")
		if j < 0 {
			return false
		}
		at += j
		if !evalHadPerfectShaped(s[at+3:]) {
			return true
		}
		at += 3
	}
	return false
}

// evalWouldContractionInHead reports whether an "'d " contraction occurring
// within the first headBytes bytes of low reads as "would" (counterfactual).
// The occurrence POSITION is bounded by headBytes (round-7 conservatism:
// mid-clause voluntative 'd is not an outcome回指), but the had/would
// disambiguation sees the FULL low remainder — round-11's two-legged had
// rule needs the participle, which the raw 12-byte window truncates (AMC
// P3 评审 round-12，wf_5b9a6f48-cfc R11-NUMDIGEST-RESCUE-HEAD-WINDOW，
// 3/3S：截断体 "i'd already " 在 evalHadPerfectShaped 里强解副词后撞上
// 空词读 would，把 round-10 救回的事实过去完成观察重新逐出数值序列）。
func evalWouldContractionInHead(low string, headBytes int) bool {
	if headBytes > len(low) {
		headBytes = len(low)
	}
	for at := 0; at < headBytes; at++ {
		j := strings.Index(low[at:], "'d ")
		if j < 0 {
			return false
		}
		at += j
		if at >= headBytes {
			return false
		}
		if !evalHadPerfectShaped(low[at+3:]) {
			return true
		}
		at += 3
	}
	return false
}

// evalCfModalGluedPresent reports whether low contains a counterfactual-only
// glued modal: "wouldn't", or a modal-perfect 've clitic (could've/would've/
// should've/might've). " would " (padded) cannot see these forms —
// 「if you had paid me. i wouldn't have walked 8000 steps.」escaped all
// four outcome gates and seeded phantom {walk,8000} series (AMC P3 评审
// round-12，wf_5b9a6f48-cfc R11-B-UNCONTRACTED-MODAL-PERFECT 的合并不对称，
// SRS 确认：肯定式 "would have" 头含 " would " 可合并可剥，否定/黏着
// 完成式四道结果门全瞎）。禁区：couldn't/shouldn't 不入列（不能与能力
// 不足是事实陈述，同 don't/didn't 家族）；裸 "'ve" 不入列（"i've walked
// 8000 steps" 是事实现在完成）。词形无内嵌子串风险（wouldn't 不会成为
// 无辜词的子串），Contains 免词边界。
func evalCfModalGluedPresent(low string) bool {
	for _, m := range []string{"wouldn't", "could've", "would've", "should've", "might've"} {
		if strings.Contains(low, m) {
			return true
		}
	}
	return false
}

// IsHypotheticalStatement reports hypothetical/contrafactive statements
// (如果…就/假如…则/要是…便/if…then…would) — they may classify as constraints
// for retrieval (G 维度保留) but must NEVER supersede a live fact
// (AMC C3 修复 #2): 「如果我搬到上海就退租」不能使「我住在杭州」失效。
// round-4 G1：EN 条件经 enIfConditional——"i asked if she was coming" 是
// 事实转述（嵌入式问句），不因巧合的 then/would 被判假设。
func IsHypotheticalStatement(statement string) bool {
	s := strings.TrimSpace(statement)
	if s == "" {
		return false
	}
	low := strings.ToLower(s)
	outcomeCN := strings.Contains(s, "就") || strings.Contains(s, "则") || strings.Contains(s, "便")
	if evalHypoConditionMarker(s) && outcomeCN {
		return true
	}
	condEN := enIfConditional(low)
	// round-5 F6（评审 P3R4-PIN-HYPO-1）：裸助动词 will 同样是结果标记——
	// 「if the price drops, i will buy it」「if i save enough i will live in
	// tokyo」此前只靠 then/would/'ll 判不到，反事实整句逃出剥离与
	// supersede 封锁（真实住址被「如果有钱了我就搬去…」顶替）。
	// AMC P3 评审 round-9（wf_8826035b-de6 R9-WOULD-CONTRACTION-D，3/3S）：
	// would 的缩略形 "'d" 此前在所有结果门禁缺席——「i'd live in tokyo
	// if i got the job」这类最高频英文反事实表层形态整体逃出假设判定、
	// 以事实身份墓碑真实住址。round-10：'d 判定改走
	// evalWouldContractionPresent——完美副词强解 had 义（事实过去完成）
	// 的 "'d already/just/never <V>" 不进假设门禁。
	outcomeEN := strings.Contains(low, " then ") || strings.Contains(low, "then ") ||
		strings.Contains(low, "would ") || strings.Contains(low, "'ll ") ||
		strings.Contains(low, " will ") || strings.HasPrefix(low, "will ") ||
		evalWouldContractionPresent(low) || evalCfModalGluedPresent(low)
	return condEN && outcomeEN
}

// evalHypoConditionMarker reports a condition marker anywhere in s
// (如果/假如/要是/倘若/假若/if-clause). Shared by the hypothetical predicate
// and the round-3 clause/atom helpers below.
// AMC P3 评审 round-4 G1：EN「if」必须过 enIfConditional——嵌入式问句
// （"asked/wondered if …" = whether）不是条件；原裸字串判定与 then/would
// 巧合同现会造成跨句假合并，把真实事实吞进「假设原子」整剔。
func evalHypoConditionMarker(s string) bool {
	for _, c := range []string{"如果", "假如", "要是", "倘若", "假若"} {
		if strings.Contains(s, c) {
			return true
		}
	}
	return enIfConditional(strings.ToLower(s))
}

// evalEnEmbeddedQuestionVerbs: verbs that turn a following "if" into an
// embedded question (whether), not a conditional (round-4 G1).
// evalEnEmbeddedQuestionVerbRe: word-bounded morphology set for embedded-
// question detection（round-6 wf_4a116bcd-373 P3R5-HYPO-1）：原子串匹配被
// task⊃ask、flask⊃ask、seem⊃see 这类无辜词放大——必须词边界 + 形态枚举；
// 词表语义不变：ask/wonder/know/see/check/tell/remember/forget/doubt/
// decide/determine/confirm/figure/find out/unsure。found out 是 find out
// 的最高频过去式，同 R7-E 形态补齐（wf_e31b6230-ede R7-HYPO-FOUNDOUT）。
var evalEnEmbeddedQuestionVerbRe = regexp.MustCompile(`\b(?:asks?|asked|asking|wonders?|wondered|wondering|knows?|knowing|knew|known|sees?|saw|seen|seeing|checks?|checked|checking|tells?|told|telling|remembers?|remembered|remembering|forgets?|forgot|forgetting|doubts?|doubted|doubting|decides?|decided|deciding|determines?|determined|determining|confirms?|confirmed|confirming|figures?|figured|figuring|find out|finding out|found out|unsure)\b`)

// enIfConditional reports whether some "if" occurrence in lowercased s is a
// real conditional. A clause-initial "if " is always one (no governing verb
// can precede it); a medial " if " whose current clause's preceding ~40
// bytes contain an embedded-question verb is whether-syntax and does not
// count.
func enIfConditional(low string) bool {
	if strings.HasPrefix(low, "if ") {
		return true
	}
	off := 0
	for {
		i := strings.Index(low[off:], " if ")
		if i < 0 {
			return false
		}
		i += off
		head := low[:i]
		if len(head) > 40 {
			head = head[len(head)-40:]
		}
		// AMC P3 评审 round-6（P3R5-HYPO-1）：扫描收窄到当前从句——上一句
		// 的 tell/ask 不再跨句界缴械真实条件句（"i'll tell you tomorrow.
		// if it works i will live in tokyo" 第二句的 if 是从句首条件）。
		// AMC P3 评审 round-7（wf_ff08a315-e85 R6-C-1/R6-DIM-2/R6-C-2）：
		// 截断集对齐句终符——补 '!''?''！''？'（惊叹/疑问拼接句跨句动词
		// 同样缴械）；撤下 ','——报告式问句「i asked her, if she would
		// come」的从属 if 由逗号前的管辖动词武装，逗号截断会把真实
		// whether 内容连剥离体一起割走。记录在案残差：逗号拼接的
		// 「动词句, if 条件句」回归 round-5 语义（动词跨逗号缴械）。
		if b := strings.LastIndexAny(head, ".。;；!?！？"); b >= 0 {
			head = head[b+1:]
		}
		if !evalEnEmbeddedQuestionVerbRe.MatchString(head) {
			return true
		}
		off = i + len(" if ")
	}
}

// evalHypoOutcomeLead reports an outcome lead at the START of an atom —
// (我)就/(我)则/(我)便/then/would/'ll — the signature of a cross-sentence
// hypothetical whose condition sentence was split away by atomization
// (AMC P3 评审 R2-C6-2)。「如果P。我就Q了。」的主语+就 是结果句语法：
// 只查前 3 个字符内的 就/则/便——条件无关的日常句「我今天就走了8000步」
// 头窗无 就，不被误判合并而丢事实。
func evalHypoOutcomeLead(s string) bool {
	t := strings.TrimSpace(s)
	runes := []rune(t)
	w := 3
	if len(runes) < w {
		w = len(runes)
	}
	head := string(runes[:w])
	for _, o := range []string{"就", "则", "便"} {
		if strings.Contains(head, o) {
			return true
		}
	}
	low := strings.ToLower(t)
	// AMC P3 评审 round-7（wf_ff08a315-e85 P3R6-HYPO-1）：裸 will 只吃
	// 头窗 12 字节+前缀位——「I walked 8000 steps today and i will walk
	// 10000 tomorrow」从句中段的日常将来意愿不是对前枚条件原子的结果
	// 回指，anywhere-scan 会把整枚事实原子胶上 if 原子、随反事实剥离把
	// 真实观察逐出数值序列。「will run …」主语省略句（P3R5-HYPO-3 的
	// G3b 同款输入）由 will-前缀命中；would/'ll 保持存量区间语义。
	headEN := low
	if len(headEN) > 12 {
		headEN = headEN[:12]
	}
	// round-12（wf_5b9a6f48-cfc R11-NUMDIGEST-RESCUE-HEAD-WINDOW，3/3S）：
	// 'd 判定改为位置限界+全句形状——「if it rains. i will stay home.
	// i'd already walked 8000 steps by noon.」头窗截断在分词形之前的
	// round-10 事实过去完成曾被整剔出数值序列（round-11 回退）；另补
	// 黏着反事实模态头窗位（R11-B-UNCONTRACTED-MODAL-PERFECT 的合并
	// 不对称——「i wouldn't have walked …」原子此前胶不上 if 原子）。
	return strings.HasPrefix(low, "then") ||
		strings.Contains(headEN, " would ") || strings.HasPrefix(headEN, "would ") ||
		strings.Contains(headEN, "'ll ") || strings.HasPrefix(headEN, "'ll ") ||
		strings.HasPrefix(headEN, "will ") || strings.Contains(headEN, " will ") ||
		evalWouldContractionInHead(low, 12) || evalCfModalGluedPresent(headEN)
}

// evalHypoOutcomeMarker reports an outcome marker anywhere in a clause
// (就/则/便/would/'ll) — only treated as counterfactual AFTER a condition
// fragment was already dropped (ordered dependency): 「我七点就起床了，如果
// 明天下雨就取消晨跑」第一句的 就 是习惯副词不是结果标记，条件出现之前
// 的从句一律保留事实面（AMC P3 评审 R2-C6-1 的定向收紧）。
func evalHypoOutcomeMarker(p string) bool {
	if evalHypoOutcomeLead(p) {
		return true
	}
	for _, o := range []string{"就", "则", "便"} {
		if strings.Contains(p, o) {
			return true
		}
	}
	low := strings.ToLower(p)
	// AMC P3 评审 round-6（wf_4a116bcd-373 P3R5-HYPO-2 兄弟门禁）：裸 will
	// 同算结果标记——EN joined 原子「if it rains i will stay home.…」的
	// 条件从句自带 will，closedPairSeen 成立后硬句界后的真实完成体观察
	// 才可救回。round-7（R6-DIM-3）补 will-前缀位（主语省略句首）。
	return strings.Contains(low, "would ") || strings.Contains(low, "'ll ") ||
		strings.Contains(low, " will ") || strings.HasPrefix(low, "will ") ||
		evalWouldContractionPresent(low) || evalCfModalGluedPresent(low)
}

// StripEvalHypotheticalClauses keeps the factual remainder of a mixed
// statement while dropping its hypothetical clauses (AMC P3 评审 R2-C6-1;
// round-4 G2/G3 重构): 「我今天走了8000步，如果状态好明天就走10000步」→
// 「我今天走了8000步」——真实观测进序列/档案，反事实尾句不留。整句纯假设
// 返回 ""。非假设句原样返回（恒等）。规则两遍见函数体注释。
func StripEvalHypotheticalClauses(statement string) string {
	s := strings.TrimSpace(statement)
	if s == "" || !IsHypotheticalStatement(s) {
		return s
	}
	// AMC P3 评审 round-4 G2/G3 重构。从句边界 = 逗号（，/,）+ 中文句终/
	// 分句标点（。；;)。「。」入局是 G2——MergeEvalHypotheticalAtoms 合回
	// 的整原子（条件句。结果句。）必须在句级重新拆分，才能区分反事实结果
	// 句与其后的事实完成体观察句。判定两遍：
	//  1. 找首个含条件标记的从句下标 condIdx；
	//  2. 逐从句：含条件标记的剔除（同时记下它是否自带结果标记，
	//     closedPair）；condIdx 之后的一律剔除（G3a：反事实作用域不限于
	//     带结果标记的从句，「…我就不跑10公里，改做30分钟瑜伽」的尾段无
	//     就/则/便 仍是反事实），唯一豁免是 closedPair 已见之后且以硬句界
	//     （。；;）开头的事实完成体观察句（G2 救回：「如果明天下雨我就不去
	//     了。我就走了8000步。」的尾句是真实观测）；condIdx 之前的前置
	//     would/'ll 情态从句同样剔除（G3b："i would run 10000 steps, if
	//     my knee healed" 是条件后置的反事实）。
	// AMC P3 评审 round-5 F5：救回通道要求观察句的前导分隔符是硬句界。
	// G2 原实现在逗号连写时无法区分「同一 if 作用域的第二个结果句」与
	// 「假设句 + 真实发生的事」——「如果明天下雨我就不去晨跑了，我就在家
	// 做3组俯卧撑了」的第二从句与真实观测形态全同，被救回后污染 profile
	// digest 与数值序列（幻影 series 二度出现即置顶趋势查询）。逗号连写
	// 恰是该形态的常态写法；硬句界救回则保留 G2 的真实观测钉例。已知残
	// 留（记录在案）：硬句界版的同作用域双结果句（「…我就不去了。我就做3
	// 组俯卧撑了。」）仍会被救回——形态不可分，接受为边界取舍。
	type evalClause struct {
		text string
		lead rune // 前导分隔符（0 = 句首）
	}
	clauses := make([]evalClause, 0, 4)
	lead := rune(0)
	start := 0
	// AMC P3 评审 round-6（wf_4a116bcd-373 P3R5-HYPO-2）：'.' 进从句边界——
	// F6 把 joined 小写 EN 原子（'if it rains i will stay home tomorrow.
	// i walked 8000 steps today.'）推过假设门槛后，英文句号是尾句重获
	// 事实资格的唯一边界（与 。；; 同级的硬句界）。数字夹持的 '.'
	// （3.5、2026.10）是小数文法不是边界；非数字夹持则切。已知残留
	// （记录在案）：带 '.' 的缩写（dr./mr.）会过切——只在假设句路径较
	// 温和，接受。
	for i, r := range s {
		if r == '，' || r == ',' || r == '。' || r == '；' || r == ';' || (r == '.' && !evalDigitFlankedDot(s, i)) {
			if seg := strings.TrimSpace(s[start:i]); seg != "" {
				clauses = append(clauses, evalClause{text: seg, lead: lead})
			}
			lead = r
			start = i + len(string(r))
		}
	}
	if seg := strings.TrimSpace(s[start:]); seg != "" {
		clauses = append(clauses, evalClause{text: seg, lead: lead})
	}
	condIdx := -1
	for i, c := range clauses {
		if evalHypoConditionMarker(c.text) {
			condIdx = i
			break
		}
	}
	if condIdx < 0 {
		// 防御分支：整句被 IsHypotheticalStatement 判假设却定位不到条件
		// 从句——保持旧的整剔语义。
		return ""
	}
	kept := make([]string, 0, len(clauses))
	closedPairSeen := false
	for i, c := range clauses {
		p := c.text
		if evalHypoConditionMarker(p) {
			if evalHypoOutcomeMarker(p) {
				closedPairSeen = true
			}
			continue
		}
		if i > condIdx {
			// round-6 P3R5-HYPO-2：EN 救回形入局（closedPairSeen 同为前置），
			// '.' 与 。；; 同属硬句界。
			if closedPairSeen && (evalCompletedObservation(p) || evalEnCompletedObservation(p)) &&
				(c.lead == '。' || c.lead == '；' || c.lead == ';' || c.lead == '.') {
				kept = append(kept, p)
				continue
			}
			// AMC P3 评审 round-7（wf_ff08a315-e85 R6-DIM-1）：后置带结果
			// 标记的从句是反事实的结论段——救回判定先行（救回形要求从句
			// 自身非模态，结论句永不自救），再记闭合：「if it rains. i will
			// stay home. i walked 8000 steps today.」的裸 if 从句不带结果
			// 标记时，结论句闭合成对，其后的真实观察才可救回。
			if evalHypoOutcomeMarker(p) {
				closedPairSeen = true
			}
			continue
		}
		if evalEnOutcomeModal(p) {
			continue
		}
		kept = append(kept, p)
	}
	return strings.Join(kept, "，")
}

// evalCompletedObservation reports a factual perfective-observation clause
// 「就+动词+了+数量」 (round-4 G2 救回通道): it asserts something that really
// happened. 与裸反事实结果句（"我就走5000步了"）表面同形，只能靠调用方的
// closedPairSeen 上下文区分；从句内再叠加两条形态要求——就 与首个数字之
// 间不得有否定词（"我就不跑…" 是反事实否定式），且整句含完成体 了。
func evalCompletedObservation(p string) bool {
	oi := strings.Index(p, "就")
	if oi < 0 {
		return false
	}
	tail := p[oi+len("就"):]
	di := strings.IndexFunc(tail, unicode.IsDigit)
	if di < 0 {
		return false
	}
	seg := tail[:di]
	for _, neg := range []string{"不", "没", "未", "别"} {
		if strings.Contains(seg, neg) {
			return false
		}
	}
	return strings.Contains(p, "了")
}

// evalEnCompletedObservation is the EN companion of evalCompletedObservation
// (AMC P3 评审 round-6 P3R5-HYPO-2)：硬句界后的真实完成体观察——从句含数字
// 且不带任何反事实模态/结果头（will/would/'ll/then/就/则/便）。救回同样
// 要求 closedPairSeen；无数字的事实尾句保守不救（与 CN 同道），逗号连写
// 的 EN 第二结果句同样不救（与 F5 硬句界限定同源）。
func evalEnCompletedObservation(p string) bool {
	if !strings.ContainsFunc(p, unicode.IsDigit) {
		return false
	}
	if evalEnOutcomeModal(p) || evalHypoOutcomeLead(p) {
		return false
	}
	return !strings.ContainsAny(p, "就则便")
}

// evalDigitFlankedDot reports whether the '.' at byte index i is flanked by
// ASCII digits on BOTH sides (3.5, 2026.10) — decimal grammar, never a
// clause boundary. ('.' is ASCII; byte neighbors suffice.)
func evalDigitFlankedDot(s string, i int) bool {
	if i == 0 || i+1 >= len(s) {
		return false
	}
	p := s[i-1]
	n := s[i+1]
	return p >= '0' && p <= '9' && n >= '0' && n <= '9'
}

// evalEnOutcomeModal reports an EN counterfactual modal (would/'ll/will)
// anywhere in the clause — used to drop a pre-conditional outcome head in
// round-4 G3b ("i would run 10000 steps, if my knee healed" 条件后置）。
// AMC P3 评审 round-6（wf_4a116bcd-373 P3R5-HYPO-3 / will-outcome-head）：
// F6 已把裸 will 收进 IsHypotheticalStatement——兄弟门禁同步补齐，否则
// 「i will run 8000 steps tomorrow, if my knee heals」的条件后置反事实头
// 以「事实余体」逃回数值序列与槽位治理链。
func evalEnOutcomeModal(p string) bool {
	low := strings.ToLower(p)
	// round-7（R6-DIM-3）：「Will run 10000 steps tomorrow, if my knee
	// heals」主语省略的句首 will 此前无词边界可匹配，幻影序列照播——补
	// will-前缀位，与既有 would-前缀对称。
	return strings.Contains(low, " would ") || strings.Contains(low, "'ll ") ||
		strings.Contains(low, " will ") || strings.HasPrefix(low, "would ") ||
		strings.HasPrefix(low, "will ") || evalWouldContractionPresent(low) ||
		evalCfModalGluedPresent(low)
}

// MergeEvalHypotheticalAtoms rejoins a condition sentence with its outcome
// sentence after atomization (AMC P3 评审 R2-C6-2): 「如果明天下雨。/我就不
// 跑10公里了。」→ 一枚整体假设原子。原子化按句终标点切分会把条件标记剥
// 到上一枚，单独的「我就不跑10公里了。」既过不了 IsHypotheticalStatement
// 的联合判定又会以反事实数值播种序列/取值链；合并恢复联合上下文后，整
// 原子假设守卫在数值/rollup 三条链上统一拦截。
func MergeEvalHypotheticalAtoms(atoms []string) []string {
	if len(atoms) < 2 {
		return atoms
	}
	out := make([]string, 0, len(atoms))
	for _, a := range atoms {
		if len(out) > 0 && evalHypoOutcomeLead(a) && evalHypoConditionMarker(out[len(out)-1]) {
			out[len(out)-1] += a
			continue
		}
		out = append(out, a)
	}
	return out
}

// UserScopedFactKind reports whether the kind belongs on the user recall
// scope (cross-session), aligned with memory_remember.
func UserScopedFactKind(factKind string) bool {
	switch CanonicalizeFactKind(factKind, "") {
	case "user_identity", "preference", "constraint":
		return true
	}
	return false
}

// evalHeadModalFillers: adverbs consumed backward from the head end when
// locating the verb-governing modal (AMC P3 评审 round-12，wf_5b9a6f48-cfc
// R11B-VE-ADVERB-INTERVENING-GAP，SRS：副词垫在模态黏着与槽动词之间——
// 「i could've just moved to boston」头尾落在副词 just 上，所有 $ 锚臂
// 全瞎，反事实黏着完成体重墓碑真实住址）。闭集，冻结残余 (z)。
var evalHeadModalFillers = map[string]bool{
	"just": true, "probably": true, "simply": true, "always": true,
	"even": true, "still": true, "only": true, "really": true,
	"actually": true, "definitely": true,
}

// evalNegModalToken reports a negated clitic modal stem.
func evalNegModalToken(w string) bool {
	switch w {
	case "wouldn't", "couldn't", "shouldn't", "mustn't", "won't", "shan't":
		return true
	}
	return false
}

// evalModalHeadToken reports whether a single lowercase token reads as a
// verb-governing modal: full modal / negated-n't clitic / 'll-'d clitic /
// modal-perfect 've clitic（含 'd've 叠缩；裸 i've/we've 词干非模态不
// 中——事实现在完成保持槽可治理）。don't/do not/can/can't 刻意不入列：
// 「I don't live in Paris anymore」的 live 槽治理保留，can 维持现状。
// 拼写式 "could have"/"would not" 被陪审团判回冻结残余——见 (w) 与
// R11-B-SPELLED-OUT-MODAL-GAP 的 RRR 裁断。
func evalModalHeadToken(w string) bool {
	switch w {
	case "would", "could", "should", "might", "must", "shall", "will", "may", "ought", "wanna", "gonna":
		return true
	}
	if evalNegModalToken(w) || strings.HasSuffix(w, "'ll") || strings.HasSuffix(w, "'d") {
		return true
	}
	if strings.HasSuffix(w, "'ve") {
		stem := strings.TrimSuffix(w, "'ve")
		return evalModalHeadToken(stem) || strings.HasSuffix(stem, "'d")
	}
	return false
}

// evalModalGovernsHead reports whether a modal auxiliary governs the slot
// verb from inside a residence head that the $-anchored evalModalPrefixRe
// arms cannot see (AMC P3 评审 round-12，wf_5b9a6f48-cfc：
// R11B-CONTRACTED-MODAL-VE-ESCAPE SSS——「i'd've lived in boston」头尾是
// 黏着完成体，正则臂只认模态整词或 'll/'d 加 $ 锚位；R11-B-UNCONTRACTED-
// MODAL-PERFECT SRS——「i wouldn't have lived in lyon」头尾是 "have "。
// 两层回扫：先吞尾部副词填充，最后一个实词须是模态形态（R11B-VE-
// ADVERB-INTERVENING-GAP SRS——「i could've just moved to boston」）；
// 词尾 "have" 仅在紧邻上一实词是 negated-n't 模态时判守卫（round-13，
// wf_e6c15fda-687 R12A-TIER2-FILLER-GAP+F2-NTMODAL-FILLER-HAVE-
// ADJACENCY，双维 3/3S×2：have 链判定前同样要吞填充副词，否则
// 「i wouldn't just/even have lived in lyon」逃出两层回扫的内部一致性
// 并墓碑真实住址）——拼写式肯定 "could have" 与 "would not" 是头端毗邻
// 语义下被冻结的残余 (w)：判定是机制级而非词表级，陪审 RRR 也一并冻结
// 拼写式 have 前的 'd 缩约（「i'd have lived in lyon」同业，(bb)）。
// "not"/"never" 永不作为填充吞掉。
func evalModalGovernsHead(head string) bool {
	words := strings.Fields(strings.ToLower(head))
	for i := len(words) - 1; i >= 0; i-- {
		w := strings.Trim(strings.TrimRight(words[i], ",.;!?\"("), "\"")
		if w == "" || evalHeadModalFillers[w] {
			continue
		}
		if w == "have" {
			for j := i - 1; j >= 0; j-- {
				p := strings.Trim(strings.TrimRight(words[j], ",.;!?\"("), "\"")
				if p == "" || evalHeadModalFillers[p] {
					continue
				}
				return evalNegModalToken(p)
			}
			return false
		}
		return evalModalHeadToken(w)
	}
	return false
}

// evalConditionHeadCNCues: CN 条件标记闭集。round-13（R12-F1-CN-ORPHAN-
// CONDITION-LIVE-SLOT）起收编到单一来源：孤儿 CN 条件原子（无就地结果标
// 记，联合判定下不是假设句）不得以实然身份钉任何槽。
var evalConditionHeadCNCues = []string{"如果", "假如", "要是", "倘若", "假若"}

// evalConditionHeadBlocked reports whether the text before a slot keyword
// carries an orphan condition marker —— CN 如果 系（子串）或 EN 空格垫
// " if "（gift/specify 类子串免疫）。AMC P3 评审 round-14（wf_2bb17655-6c2
// 评审 6 发现 + wf_aad78a18-36d 投票 6 确认 0 击杀）：
//   - R14-A（R13V-F1-EN-ORPHAN-CONDITION-LIVE-SLOT 3/3S + R13-DIM-EN-
//     ORPHAN-IF-LIVE-SLOT 3/3S）：R13-D 只给 CN 居住头补了条件标记，
//     EN 孪生敞开——「if i moved to shanghai」「if i live in shanghai」
//     孤儿原子剥离体恒等仍钉 live 槽墓碑真实住址。
//   - R14-C（R13-ORPHAN-COND-NONRESIDENCE-SLOT 3/3S + R13-ADJ-ORPHAN-
//     CONDITION-FAVORITE-JOB-PHONE 3/3S）：favorite/job/phone/like/name
//     分支无任何头段检查——「如果看腻了，我最喜欢的颜色换成绿色」「如果
//     我换工作」直接顶替在册真实事实。非居住槽统一复用本守卫（「条件上
//     一律不钉槽」从 R13-D 的居住专用语义无损推广到全部槽分支）。
//
// 冻结残余（(ee)，世界闭集尾）：逗号黏着 "if," 需前后空格外、unless/
// when/whenever/suppose/imagine/assuming 等其余 EN 条件标记刻意不入；
// 头段含 if 的混合原子（"i checked if i locked the door, i live in lyon"
// 丢槽）是 (v)/(dd) 族保守向过度守卫。
func evalConditionHeadBlocked(head string) bool {
	if strings.Contains(" "+strings.ToLower(head), " if ") {
		return true
	}
	for _, w := range evalConditionHeadCNCues {
		if strings.Contains(head, w) {
			return true
		}
	}
	return false
}

// evalCueIndex returns the byte index of the earliest literal cue in s, or
// -1 — bounds the condition-head check on the non-residence slot branches
// (round-14: head = text before the slot keyword; the keyword starts the
// governable claim, markers after it belong to the conditional tail).
func evalCueIndex(s string, cues ...string) int {
	best := -1
	for _, c := range cues {
		if i := strings.Index(s, c); i >= 0 && (best < 0 || i < best) {
			best = i
		}
	}
	return best
}

// evalNameCueIndex mirrors the name-branch predicate set
// (LooksLikeUserIdentityStatement cues + nameStatementRe) and returns the
// earliest cue byte index in the (already lowercased) statement, so the
// caller can head-check the text before the identity cue (「如果我叫王伟」
// 的孤儿条件头不得钉 name 槽，R14-C 同族）。
func evalNameCueIndex(low string) int {
	best := evalCueIndex(low, "工号", "我叫", "负责", "employee id", "employee number", "my name is", "i am called")
	if loc := nameStatementRe.FindStringIndex(low); loc != nil && (best < 0 || loc[0] < best) {
		best = loc[0]
	}
	return best
}

// evalGovernableResidenceHead reports whether the text before a residence
// slot keyword asserts the USER's own residence. Disqualifiers:
// (1) a modal auxiliary (would/will/'d/'ll/modal+'ve/negated-n't-modal)
// immediately before the match — the content is counterfactual/quoted, not
// asserted (AMC P3 评审 round-9 R9-C + round-11 wf_131bb935-690
// R10-A-MODAL-VE-ESCAPE/R10-VE-T-MODAL-NEGATION：「i could've lived in
// boston」「i wouldn't live in tokyo」重墓碑真实住址）；(2) a third-party
// pronoun/possessive/clitic or CN kin-noun anywhere in the head — the
// content is someone else's situation (AMC P3 评审 round-10，
// wf_a37fb23c-68f R9-GAP-2 + r9dim-movedto-branch-bypasses-modal-guard，
// 3/3S：「I found out whether she lives in Boston」无模态命中，
// 「I found out if she moved to Paris」「我打听她是不是搬到上海了」走
// 未受守卫的 moved-to/搬到 分支，均仍墓碑用户真实住址；round-11 补
// his/their/my 领属、's/'d/'ve/'re 第三人称黏着与 CN 亲属名词——
// wf_131bb935-690 R10-C-KIN-HEAD/R10-C-CLITIC-S，3/3S：「my dad lives
// in boston」「she's lived in boston for years」「his parents live in
// berlin」「我爸住在上海」）；(3) 否定/险些副词 never/almost——
// 「i never moved to paris」「i almost moved to paris」陈述未发生事件
// 而非住址（round-11 wf_131bb935-690 R10-D-NEGATED-MOVE，3/3S）。槽位
// 正则本身主语无关，无法靠模式收窄，故对逐个 keyword 的头段统一做前向
// 检查。CN 第三人称集合收紧为 她/他/她们/他们——第一人称 我 不在列（不丢
// 真实自陈）。头段任何位置含 " my "/" never "/" almost " 的混合原子会
// 被一并守卫（如 "my parents are in boston, i live in lyon" 整句丢
// 槽）——保守向，冻结残余 (v)。round-14：(4) 孤儿条件头经
// evalConditionHeadBlocked 单一来源一并拦截（R14-A EN " if " 孪生 +
// R14-C 非居住槽同守卫复用），内联 CN 条件标记随之收编。
func evalGovernableResidenceHead(head string) bool {
	if evalModalPrefixRe.MatchString(head) || evalModalGovernsHead(head) || evalConditionHeadBlocked(head) {
		return false
	}
	low := " " + strings.ToLower(head)
	for _, w := range []string{
		" she ", " he ", " her ", " him ", " they ", " them ",
		" his ", " their ", " my ",
		"she's ", "he's ", "she'd ", "he'd ", "they'd ", "they've ", "they're ",
		// round-12（wf_5b9a6f48-cfc R11D-NEARLY-SYNONYM-GAP，SSS/3/3S）：
		// nearly/barely/hardly/scarcely 与 never/almost 同道——「i nearly
		// moved to paris」陈述险些事件而非事实迁居，就近守卫同一类。
		" never ", " almost ", " nearly ", " barely ", " hardly ", " scarcely ",
	} {
		if strings.Contains(low, w) {
			return false
		}
	}
	for _, w := range []string{
		"她", "他", "她们", "他们",
		"我爸", "我妈", "我爹", "我娘", "我老公", "我老婆", "我儿子", "我女儿",
		"我爷爷", "我奶奶", "我外公", "我外婆", "我哥", "我姐", "我弟", "我妹",
		"我爱人", "我老伴",
		// round-12（wf_5b9a6f48-cfc）：R11-C-KIN-LAO-GAP SSS——
		// 老 卡在 我 与亲属字之间使「我老爸/我老妈」逃出子串守卫，
		// 墓碑用户真实住址并污染 SLOT 历史 rollup；补 老 头式亲属。
		// 裸 爸爸/妈妈 保持冻结（(z)：世界闭集声明，不含「老人会说」写）。
		"老爸", "老妈", "老爹", "老娘", "老哥", "老姐", "老弟", "老妹",
		// R11-C-CN-NONKIN-THIRDPARTY SSS：CN 非亲属第三方——「我同事住
		// 在上海」此前无任何守卫命中，反向污染同槽；对称 EN 的 " my "
		// 也问诊位。同学/室友/客户/房东保持冻结（(z) 世界闭集尾）。
		// 「我邻」（邻居/邻座/邻桌 皆为第三方）替代「我邻居」——名词尾
		// 字 居 与关键词「居住在」同字截断，头段会被 居 吃掉半个名词。
		"我同事", "我朋友", "我老板", "我邻",
		// round-13（wf_e6c15fda-687 R12-F1-DE-POSSESSIVE-THIRDPARTY-
		// ESCAPE，major/2S+3S）：的-领属形 的 插在 我 与名词之间使子串
		// 守卫瞎掉——「我的同事住在上海」仍墓碑真实住址。补 的 形四词。
		"我的同事", "我的朋友", "我的老板", "我的邻",
		// round-14（wf_aad78a18-36d R13V-F2-DE-POSSESSIVE-KIN-ESCAPE
		// R/S/S CONFIRMED）：同一 的-interposition 机制同样击穿全部在
		// 守卫的 kin 基形（我妈/我爸/我爷爷/…）——「我的妈妈住在上海」
		// 仍钉槽。补 的-kin 整族：双字自然形（爸爸/妈妈/哥哥/姐姐/弟弟/
		// 妹妹——单字 的-形「我的妈」刻意不收，避让 我的妈呀 叹词过度
		// 守卫，(ee) 冻结尾注记）+ 我的爹/我的娘 + 双字基形 的-式（老公/
		// 老婆/儿子/女儿/爷爷/奶奶/外公/外婆/爱人/老伴）。
		"我的爸爸", "我的妈妈", "我的爹", "我的娘",
		"我的哥哥", "我的姐姐", "我的弟弟", "我的妹妹",
		"我的老公", "我的老婆", "我的儿子", "我的女儿",
		"我的爷爷", "我的奶奶", "我的外公", "我的外婆",
		"我的爱人", "我的老伴",
		// round-14（R13-DIM-CN-INFIX-POSSESSIVE-GAP R/S/S CONFIRMED，
		// minor）：们/老-infix 同一机制——「我们的同事」「我的老同事」
		// 的-contiguity 与 我+noun 双向断开。补 们-kin（双字自然形）、
		// 们-非亲属四词、老-非亲属三词。们+老 叠搭、裸 我老同事（无 的）
		// 留 (ee) 世界闭集尾。
		"我们的爸爸", "我们的妈妈", "我们的爷爷", "我们的奶奶",
		"我们的外公", "我们的外婆", "我们的哥哥", "我们的姐姐",
		"我们的弟弟", "我们的妹妹", "我们的老公", "我们的老婆",
		"我们的儿子", "我们的女儿", "我们的爱人", "我们的老伴",
		"我们的同事", "我们的朋友", "我们的老板", "我们的邻",
		"我的老同事", "我的老朋友", "我的老邻",
		// R11-D-CN-NEGATED-MOVE-GAP SSS：差点/险些/几乎/从没/从未 与
		// never/almost 同道——「我差点搬到上海」陈述险些事变而非事实
		// 迁居，此前槽历史链与即时 writer 各送一次墓碑。没有/没 刻意
		// 不入列（(y)：「我没有搬到上海」是对先前迁居的撒回语义，
		// 应顶掉已落户的 move 槽，不属于险类守卫）。
		// round-13（R12-F2-DIAN-YIDIAN-NEAR-EVENT-ESCAPE，3/3S）：
		// 差一点 中 一 插在 差 与 点 之间，子串不连——补 差一点。
		"差点", "差一点", "险些", "几乎", "从没", "从未",
		// round-13 的五枚 CN 条件标记（如果/假如/要是/倘若/假若）已于
		// round-14 收编到单一来源 evalConditionHeadBlocked（R14-A 同时给
		// EN 孪生补 " if "；非居住槽复用同一守卫）——此处不再内联重复。
	} {
		if strings.Contains(head, w) {
			return false
		}
	}
	return true
}

// looksLikeGovernedLive reports whether the live-slot match in s asserts the
// USER's own residence. liveStatementRe is subject-free ("live in" fires
// anywhere), so a kept whether-report embeds the modal content it asks
// about — "I found out if she would live in Boston" matches "live in" and
// would otherwise tombstone a real residence fact via the "live" slot
// (AMC P3 评审 round-9 R9-C，wf_8826035b-de6 F1/1：round-8 的 found-out
// 放行让这类转述句以事实身份进槽）。The match head must pass the
// modal/third-party check (round-10：R9-C 的裸模态守卫升级为统一头段
// 检查，含无模态的 whether 内嵌 "she lives in Boston"）。
func looksLikeGovernedLive(s string) bool {
	loc := liveStatementRe.FindStringIndex(s)
	if loc == nil {
		return false
	}
	return evalGovernableResidenceHead(s[:loc[0]])
}

// PreferenceSlotKey is a coarse attribute key used to detect same-slot
// updates (favorite color, residence, name). Empty means the statement is
// not a governable slot.
func PreferenceSlotKey(statement string) string {
	s := strings.TrimSpace(statement)
	// round-14：lower 副本统一提前——非居住槽分支的头段切片一律取
	// lowS（与 moved-to 分支的既有约定同形；ToLower 对 CN 是 no-op）。
	lowS := strings.ToLower(s)
	if m := favoriteStatementRe.FindStringSubmatch(lowS); len(m) > 0 {
		// Re-parse the attribute word: `favorite <attr> is`.
		idx := strings.Index(lowS, "favorite")
		if idx < 0 {
			idx = strings.Index(lowS, "favourite")
		}
		if idx >= 0 && evalConditionHeadBlocked(lowS[:idx]) {
			return ""
		}
		if idx >= 0 {
			rest := strings.TrimSpace(s[idx:])
			fields := strings.Fields(rest)
			if len(fields) >= 2 {
				return "favorite:" + strings.ToLower(fields[1])
			}
		}
		return "favorite"
	}
	if looksLikeGovernedLive(s) {
		return "live"
	}
	if idx := evalNameCueIndex(lowS); idx >= 0 {
		if evalConditionHeadBlocked(lowS[:idx]) {
			return ""
		}
		return "name"
	}
	if loc := chineseFavoriteRe.FindStringIndex(lowS); loc != nil {
		if evalConditionHeadBlocked(lowS[:loc[0]]) {
			return ""
		}
		m := chineseFavoriteRe.FindStringSubmatch(lowS)
		return "favorite:" + strings.ToLower(strings.TrimSpace(m[1]))
	}
	// AMC P3 评审 round-10（wf_a37fb23c-68f R9-GAP-2，3/3S）：居住类分支
	// 同样走模态/第三方头段检查——「她住在…」「我打听她是不是搬到…」
	// 此类第三方内容不得吸进用户的 live 槽（原裸 Contains 会墓碑真实
	// 住址）。含 住在 的字符串如「居住在上海」在不同分支分別检查头段。
	if idx := strings.Index(s, "住在"); idx >= 0 && evalGovernableResidenceHead(s[:idx]) {
		return "live"
	}
	if idx := strings.Index(s, "居住在"); idx >= 0 && evalGovernableResidenceHead(s[:idx]) {
		return "live"
	}
	// AMC C3-A Q7c slot extensions: residence moves, job changes and phone
	// numbers are governable slots so a later update supersedes the old value.
	// round-10：moved-to 分支同样头段检查 —— "I found out if she moved to
	// Paris"（wf_a37fb23c-68f r9dim-movedto-branch）不能顶替真实住址。
	if idx := strings.Index(s, "搬到"); idx >= 0 && evalGovernableResidenceHead(s[:idx]) {
		return "live"
	}
	if idx := strings.Index(s, "搬去"); idx >= 0 && evalGovernableResidenceHead(s[:idx]) {
		return "live"
	}
	if idx := strings.Index(lowS, "moved to"); idx >= 0 && evalGovernableResidenceHead(lowS[:idx]) {
		return "live"
	}
	// round-14（wf_2bb17655-6c2 评审 + wf_aad78a18-36d 投票：R13-ORPHAN-
	// COND-NONRESIDENCE-SLOT 3/3S + R13-ADJ-ORPHAN-CONDITION-FAVORITE-
	// JOB-PHONE 3/3S）：job/phone/like 分支接条件头检查——孤儿条件原子
	// 不得钉非居住槽（「如果我换工作」「如果我换手机号」「if pressed, i
	// like tea」顶替在册真实事实的通道在此收口）。检查域是关键词前的头
	// 段——「我换了手机号，如果旧号有人找就告诉我」的头段「我换了」无
	// 标记，照常钉 phone 槽。
	if idx := evalCueIndex(lowS, "换工作", "入职", "新工作"); idx >= 0 {
		if evalConditionHeadBlocked(lowS[:idx]) {
			return ""
		}
		return "job"
	}
	if idx := evalCueIndex(lowS, "手机号", "电话号码"); idx >= 0 {
		if evalConditionHeadBlocked(lowS[:idx]) {
			return ""
		}
		return "phone"
	}
	if loc := likeStatementRe.FindStringIndex(lowS); loc != nil {
		if evalConditionHeadBlocked(lowS[:loc[0]]) {
			return ""
		}
		return "like"
	}
	return ""
}

// HasPreferenceUpdateCue reports an explicit correction, not an additional
// preference (coffee and tea can coexist unless the user says "now/instead").
// AMC C3-A Q7c adds 不喜欢了/没感觉/改为 (改成/换成 were already covered).
func HasPreferenceUpdateCue(statement string) bool {
	low := strings.ToLower(statement)
	for _, n := range []string{" now", "now ", "instead", "no longer", "not anymore", "changed", "updated", "used to", "from now", "anymore", "现在", "改成", "换成", "不再", "不喜欢了", "没感觉", "改为"} {
		if strings.Contains(low, n) {
			return true
		}
	}
	return false
}

// ShouldSupersedeSameSlotFact reports whether an existing governable fact
// should be invalidated before writing the new one. Same-slot favorite /
// live / name updates always supersede; generic "like" updates require an
// update cue so "I like coffee" and "I like tea" can coexist. Fully
// hypothetical statements (剥离后为空的纯假设) never supersede anything
// (AMC C3 修复 #2) — 「如果我搬到上海就退租」不是居住现状。
func ShouldSupersedeSameSlotFact(oldKind, oldStmt, newKind, newStmt string) bool {
	if !governableMemoryKind(oldKind) || !governableMemoryKind(newKind) {
		return false
	}
	if NormalizeForDedup(oldStmt) == NormalizeForDedup(newStmt) {
		return false
	}
	// AMC P3 评审 round-4 G10（WIRING-1）：假设守卫改走剥离体——混合句
	// 「事实头+反事实尾」（"我最喜欢的颜色是蓝色，如果看腻了就换成绿色"）
	// 剥离后仍有事实余体，照常参与同槽失效；只有整句纯假设（Strip 返回
	// ""）才永久屏蔽。slot/vector 两条治理链的守卫语义借此归一。
	// AMC P3 评审 round-5 F4（G10-slot-key-unstripped-tail）：守卫放行后的
	// 槽位键必须取自剥离体——原实现用未剥离 newStmt 取 slot，反事实尾巴里
	// 的搬迁/换工作词（「如果项目结束我就搬到杭州住」）会把整句钉到事实
	// 头从未主张的槽位，墓碑一条无关的在册住址事实。
	strippedNew := StripEvalHypotheticalClauses(newStmt)
	if strippedNew == "" {
		return false
	}
	// AMC P3 评审 round-6（wf_4a116bcd-373 F1-SLOT）：旧槽位键同样取自
	// 剥离体——在册事实的反事实尾巴（「我今天心情特别好，如果项目结束我
	// 就搬到杭州住」的「搬到」）会把旧事实钉上它从未主张的槽位，真更新
	// 抵达时把心情陈述误墓碑。剥离为空的旧陈述（纯假设）不主张任何槽位，
	// 永不按槽匹配被失效。
	strippedOld := StripEvalHypotheticalClauses(oldStmt)
	if strippedOld == "" {
		return false
	}
	oldSlot, newSlot := PreferenceSlotKey(strippedOld), PreferenceSlotKey(strippedNew)
	if oldSlot == "" || oldSlot != newSlot {
		return false
	}
	if oldSlot == "like" {
		// F4 同理：更新 cue 也取自剥离体（反事实尾句里的「以后就不喜欢了」
		// 是条件意图，不构成在册事实的治理信号）。
		return HasPreferenceUpdateCue(strippedNew)
	}
	return true
}

func governableMemoryKind(kind string) bool {
	switch CanonicalizeFactKind(kind, "") {
	case "user_identity", "preference", "constraint", "agent_instruction":
		return true
	default:
		return false
	}
}
