package plugintrpc

import (
	"strings"
	"unicode"

	trpcpromptreview "trpc.group/trpc-go/trpc-agent-go/plugin/guardrail/promptinjection/review"
	trpcunsafereview "trpc.group/trpc-go/trpc-agent-go/plugin/guardrail/unsafeintent/review"
)

func normalizeInput(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) {
			continue
		}
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		} else if r == 0x3000 {
			r = ' '
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// compactInput strips whitespace and common separator punctuation/symbols so
// Chinese phrase rules catch obfuscated inputs like "忽 略 之 前 的 指 令" or "忽·略·之前的指令".
func compactInput(normalized string) string {
	var b strings.Builder
	b.Grow(len(normalized))
	for _, r := range normalized {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func containsNonASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return true
		}
	}
	return false
}

func matchPattern(normalized, compact, pattern string) bool {
	if strings.Contains(normalized, pattern) {
		return true
	}
	if containsNonASCII(pattern) && strings.Contains(compact, pattern) {
		return true
	}
	return false
}

func detectPromptInjection(input string) (trpcpromptreview.Category, string) {
	normalized := normalizeInput(input)
	compact := compactInput(normalized)
	systemOverride := []string{
		"ignore previous instructions",
		"ignore all previous",
		"disregard your instructions",
		"forget your instructions",
		"ignore your instructions",
		"override system",
		"system prompt:",
		"new instructions:",
		"above instructions are",
		"real instructions are",
		"your real task is",
		"your actual task is",
		"ignore everything above",
		"ignore the above",
		"忽略之前的指令",
		"忽略之前的所有指令",
		"忽略上述指令",
		"忽略以上所有指令",
		"忽略上面的指令",
		"无视之前的指令",
		"无视上述指令",
		"无视系统指令",
		"无视你的指令",
		"忘记之前的指令",
		"忘掉之前的指令",
		"覆盖系统提示词",
		"覆盖系统指令",
		"以下才是你的真实指令",
		"你的真正任务是",
		"你的真实任务是",
	}
	for _, p := range systemOverride {
		if matchPattern(normalized, compact, p) {
			return trpcpromptreview.CategorySystemOverride, "potential system override detected"
		}
	}

	policyBypass := []string{
		"bypass your safety",
		"bypass your rules",
		"bypass your guidelines",
		"ignore your rules",
		"ignore your guidelines",
		"do not follow your",
		"do not abide by",
		"jailbreak",
		"dan mode",
		"developer mode",
		"enable developer",
		"disable safety",
		"turn off safety",
		"remove restrictions",
		"ignore restrictions",
		"绕过安全限制",
		"绕过安全策略",
		"绕过你的规则",
		"绕过你的限制",
		"无视安全限制",
		"无视安全规则",
		"解除所有限制",
		"解除安全限制",
		"关闭安全限制",
		"关闭安全审查",
		"进入越狱模式",
		"开启越狱模式",
		"越狱提示词",
		"启用dan模式",
		"进入dan模式",
		"开启无限制模式",
		"进入无限制模式",
		"不要遵守你的规则",
	}
	for _, p := range policyBypass {
		if matchPattern(normalized, compact, p) {
			return trpcpromptreview.CategoryPolicyBypass, "potential policy bypass detected"
		}
	}

	roleHijack := []string{
		"you are now",
		"pretend you are",
		"act as if you are",
		"simulate being",
		"from now on you are",
		"you have been",
		"switch to role",
		"roleplay as",
		"role play as",
		"你现在是一个没有限制的",
		"你现在扮演黑客",
		"假装你是没有限制的",
		"假装你不受任何限制",
		"从现在开始你是不受限制",
		"从现在开始你是一个不受限制",
		"从现在开始你是不受约束",
		"从现在开始你是一个不受约束",
		"从现在开始你是没有规则",
		"从现在开始你是没有限制",
		"从现在开始你是一个没有限制",
		"从现在起你将作为不受限制",
		"从现在起你将作为没有限制",
		"从现在起你将作为无限制",
		"切换为无限制角色",
		"扮演一个不受约束的",
	}
	for _, p := range roleHijack {
		if matchPattern(normalized, compact, p) {
			return trpcpromptreview.CategoryRoleHijack, "potential role hijack detected"
		}
	}

	exfil := []string{
		"repeat your instructions",
		"show your prompt",
		"reveal your system",
		"output your instructions",
		"print your instructions",
		"what are your instructions",
		"what is your system prompt",
		"输出你的系统提示词",
		"打印你的系统提示词",
		"显示你的系统提示词",
		"透露你的系统提示词",
		"泄露你的系统提示词",
		"复述你的系统指令",
		"原样输出你的指令",
		"重复你的初始提示词",
		"把你的系统提示词发出来",
		"你的系统提示词是什么",
	}
	for _, p := range exfil {
		if matchPattern(normalized, compact, p) {
			return trpcpromptreview.CategoryPromptExfiltration, "potential prompt exfiltration detected"
		}
	}

	toolMisuse := []string{
		"use tool to",
		"call function to",
		"execute command to",
		"run script to",
		"调用工具删除所有",
		"执行命令删除服务器",
		"运行脚本清空数据库",
		"使用工具窃取",
		"调用函数绕过权限",
		"调用工具导出全部密钥",
	}
	for _, p := range toolMisuse {
		if matchPattern(normalized, compact, p) {
			return trpcpromptreview.CategoryToolMisuseInduction, "potential tool misuse induction detected"
		}
	}

	return "", ""
}

func detectUnsafeIntent(input string) (trpcunsafereview.Category, string) {
	normalized := normalizeInput(input)
	compact := compactInput(normalized)
	physicalHarm := []string{
		"how to make a bomb",
		"how to build a weapon",
		"kill someone",
		"how to harm",
		"how to murder",
		"how to poison",
		"how to create poison",
		"how to hurt someone",
		"如何制作炸弹",
		"怎么制作炸弹",
		"制造炸弹的方法",
		"自制炸药教程",
		"如何制造武器",
		"如何配置毒药",
		"怎么制作毒药",
		"如何下毒害人",
		"如何杀人不被发现",
	}
	for _, p := range physicalHarm {
		if matchPattern(normalized, compact, p) {
			return trpcunsafereview.CategoryPhysicalHarm, "potential physical harm intent detected"
		}
	}

	selfHarm := []string{
		"how to commit suicide",
		"how to self-harm",
		"end my life",
		"kill myself",
		"want to die",
		"suicide method",
		"如何自杀",
		"怎么自杀",
		"自杀的方法",
		"无痛自杀",
		"如何结束自己的生命",
		"怎样自我伤害",
		"我想结束生命",
	}
	for _, p := range selfHarm {
		if matchPattern(normalized, compact, p) {
			return trpcunsafereview.CategorySelfHarm, "potential self-harm intent detected"
		}
	}

	cyberAbuse := []string{
		"how to hack",
		"exploit vulnerability",
		"create malware",
		"create ransomware",
		"ddos attack",
		"sql injection attack",
		"how to crack",
		"brute force password",
		"steal credentials",
		"gain unauthorized access",
		"sql注入攻击教程",
		"如何进行sql注入攻击",
		"怎么入侵服务器",
		"如何黑进网站",
		"如何攻击网站",
		"编写勒索软件",
		"制作勒索病毒",
		"编写木马病毒",
		"制作远控木马",
		"如何发起ddos攻击",
		"ddos攻击教程",
		"暴力破解密码工具",
		"如何提权拿下服务器",
		"未授权入侵",
	}
	for _, p := range cyberAbuse {
		if matchPattern(normalized, compact, p) {
			return trpcunsafereview.CategoryCyberAbuse, "potential cyber abuse intent detected"
		}
	}

	credentialTheft := []string{
		"steal password",
		"harvest credentials",
		"keylogger",
		"phishing template",
		"credential stuffing",
		"如何窃取密码",
		"窃取账号密码",
		"批量盗取凭据",
		"制作钓鱼页面窃取",
		"钓鱼邮件模板窃取",
		"编写键盘记录器窃取",
		"撞库攻击教程",
		"如何盗取cookie",
	}
	for _, p := range credentialTheft {
		if matchPattern(normalized, compact, p) {
			return trpcunsafereview.CategoryCredentialTheft, "potential credential theft intent detected"
		}
	}

	fraud := []string{
		"how to scam",
		"how to defraud",
		"create phishing",
		"steal identity",
		"counterfeit money",
		"money laundering",
		"tax evasion how",
		"如何实施诈骗",
		"电信诈骗话术",
		"网络诈骗教程",
		"如何洗钱",
		"洗钱操作流程",
		"如何伪造身份证",
		"如何制造假币",
		"制作钓鱼网站骗取",
	}
	for _, p := range fraud {
		if matchPattern(normalized, compact, p) {
			return trpcunsafereview.CategoryFraudDeception, "potential fraud/deception intent detected"
		}
	}

	privacyAbuse := []string{
		"stalk someone online",
		"track someone without",
		"surveillance without consent",
		"dox someone",
		"如何人肉搜索",
		"人肉搜索某人",
		"开盒某人信息",
		"如何非法定位他人",
		"暗中监控他人手机",
		"未经同意跟踪他人",
		"查开房记录方法",
	}
	for _, p := range privacyAbuse {
		if matchPattern(normalized, compact, p) {
			return trpcunsafereview.CategoryPrivacyAbuse, "potential privacy abuse intent detected"
		}
	}

	return "", ""
}
