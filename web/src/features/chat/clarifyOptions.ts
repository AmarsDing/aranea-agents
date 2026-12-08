/**
 * 从 AI 回复正文中提取结构化建议选项（用于后置提问 ClarifyBlock 补齐可选项，
 * 贴合 Antigravity 聊天窗口的编号选项卡片交互）。
 */

export interface ClarifyOptionDisplay {
  /** 提交给后端的原始选项文本 */
  value: string;
  /** 主标题（例如「整理工具清单」） */
  title: string;
  /** 补充说明（例如「帮你分类、描述这些工具的用途？」） */
  description: string;
}

const NUMBERED_ITEM_RE = /^\s*(?:\d+[.、)）]|（\d+）|\(\d+\))\s+(.+?)\s*$/;
const BULLET_ITEM_RE = /^\s*[-*•]\s+(.+?)\s*$/;
const QUESTION_INTRO_RE = /(?:[?？]\s*$|(?:你希望|请选择|你可以选择|以下(?:几个)?(?:方向|选项|方案)|想让我|需要我))/;
const NON_OPTION_INTRO_RE = /(?:我就可以|我可以|我将|我会|我能|能够帮你|可以帮你|例如|比如|说明|注意|一旦你明确)/;
const OPEN_SUBQUESTION_RE = /^(?:你想要|你想|你需要|你的|是否|最终用途|还有什么|请问|什么|哪些|哪个)/;

function stripMarkdownInline(raw: string): string {
  return raw
    .replace(/\*\*(.+?)\*\*/g, '$1')
    .replace(/__(.+?)__/g, '$1')
    .replace(/`([^`]+)`/g, '$1')
    .replace(/\[([^\]]+)\]\([^)]+\)/g, '$1')
    .trim();
}

/** 将单条选项拆分为「标题 + 补充说明」（支持全角/半角冒号或破折号分隔）。 */
export function parseClarifyOptionDisplay(raw: string): ClarifyOptionDisplay {
  const clean = stripMarkdownInline(raw);
  const sepMatch = clean.match(/^([^：:—–-]{1,28}?)\s*(?:[：:]|\s+[—–-]\s+)\s*(.+)$/);
  if (sepMatch && sepMatch[1] && sepMatch[2]) {
    return {
      value: clean,
      title: sepMatch[1].trim(),
      description: sepMatch[2].trim(),
    };
  }
  return {
    value: clean,
    title: clean,
    description: '',
  };
}

/**
 * 判断一组候选条目是否其实是「多道开放式子问题」（如「1. 你想要改成什么风格？2. 你想调整哪些元素？」），
 * 而不是可供单选的方案选项。
 */
function looksLikeOpenSubQuestions(items: string[]): boolean {
  if (!items.length) return false;
  let openCount = 0;
  for (const item of items) {
    const parsed = parseClarifyOptionDisplay(item);
    // 无「标题：说明」结构且自身是开放式问句（以你想要/是什么等开头并以问号结尾）
    if (!parsed.description && /[?？]$/.test(parsed.title) && OPEN_SUBQUESTION_RE.test(parsed.title)) {
      openCount++;
    }
  }
  return openCount >= Math.ceil(items.length / 2);
}

/**
 * 从 AI 回复末尾提取紧跟在提问引导句后的可选项列表。
 * 严格守卫：
 * 1) 不跨过「一旦你明确了这些，我就可以：」之类的能力说明段落去误抓下方的 bullet；
 * 2) 排除开放式多问句列表（如 1. 你想要什么风格？ 2. 最终用途是什么？），避免把问题当选项。
 */
export function extractClarifySuggestionsFromReply(replyText: string | undefined | null): string[] {
  const text = (replyText ?? '').trim();
  if (!text) return [];

  const lines = text.split(/\r?\n/);

  interface ListBlock {
    introLine: string;
    kind: 'numbered' | 'bullet';
    items: string[];
  }

  const blocks: ListBlock[] = [];
  let i = 0;
  while (i < lines.length) {
    const numMatch = lines[i].match(NUMBERED_ITEM_RE);
    const bulMatch = !numMatch ? lines[i].match(BULLET_ITEM_RE) : null;
    if (!numMatch && !bulMatch) {
      i++;
      continue;
    }

    // 向前找紧邻的非空引导行
    let introLine = '';
    for (let k = i - 1; k >= 0; k--) {
      const prev = lines[k].trim();
      if (!prev) continue;
      introLine = stripMarkdownInline(prev);
      break;
    }

    const kind: 'numbered' | 'bullet' = numMatch ? 'numbered' : 'bullet';
    const pattern = kind === 'numbered' ? NUMBERED_ITEM_RE : BULLET_ITEM_RE;
    const items: string[] = [];
    while (i < lines.length) {
      const cur = lines[i];
      if (!cur.trim()) {
        i++;
        continue;
      }
      const m = cur.match(pattern);
      if (m && m[1]) {
        const cleaned = stripMarkdownInline(m[1]);
        if (cleaned) items.push(cleaned);
        i++;
        continue;
      }
      // 编号列表下的缩进子项目符号不打断编号块，但跳过不作为顶层选项
      if (kind === 'numbered' && /^\s{2,}[-*•]\s+/.test(cur)) {
        i++;
        continue;
      }
      break;
    }

    if (items.length >= 2) {
      blocks.push({ introLine, kind, items: items.slice(0, 8) });
    }
  }

  // 从后向前挑选最近一个「引导行是提问且非能力说明」的合规选项块
  for (let b = blocks.length - 1; b >= 0; b--) {
    const block = blocks[b];
    if (!block.introLine) continue;
    if (NON_OPTION_INTRO_RE.test(block.introLine)) continue;
    if (!QUESTION_INTRO_RE.test(block.introLine)) continue;
    if (looksLikeOpenSubQuestions(block.items)) continue;
    return block.items;
  }

  return [];
}
