import { describe, expect, it } from 'vitest';
import { extractClarifySuggestionsFromReply, parseClarifyOptionDisplay } from '../clarifyOptions';

describe('clarifyOptions', () => {
  it('extracts numbered suggestions following the trailing question in an AI reply', () => {
    const reply = `图片里我看到了很多工具，比如：
- 开发与创作：Blender, Unity
- AI 与效率：ChatGPT, Claude

你希望我帮你处理这张图的什么？

1. **整理工具清单**：帮你分类、描述这些工具的用途？
2. **检查配置**：这些是不是你公司授权或推荐的工具？需要查合规性？
3. **导入知识**：把其中某些工具的使用规范、文档链接记入我的记忆？
4. **其他**：或者单纯想让我识别一下？

告诉我目标，我立刻执行。`;

    const opts = extractClarifySuggestionsFromReply(reply);
    expect(opts).toHaveLength(4);
    expect(opts[0]).toBe('整理工具清单：帮你分类、描述这些工具的用途？');
    expect(opts[3]).toBe('其他：或者单纯想让我识别一下？');

    const display = parseClarifyOptionDisplay(opts[0]);
    expect(display.title).toBe('整理工具清单');
    expect(display.description).toBe('帮你分类、描述这些工具的用途？');
  });

  it('returns empty list when no option block exists', () => {
    expect(extractClarifySuggestionsFromReply('请告诉我你的目标日期？')).toEqual([]);
  });

  it('does not mis-extract capability bullets after "一旦你明确了这些，我就可以：" or multi open questions', () => {
    const reply = `请告诉我：

1. 你想要改成什么风格？
   - 例如：更写实、更写意、更电影感？
2. 你想调整哪些元素？
   - 视角：俯视、平视、仰视？
   - 移除：栏杆、水印？
3. 最终用途是什么？
   - 是用作游戏场景参考、PPT 配图还是壁纸？

一旦你明确了这些，我就可以：
- 直接给出优化后的画面描述（供你参考或修改）。
- 为你生成一个专业的 AI 绘画 Prompt（适配 Midjourney/Stable Diffusion）。

等你指令！`;

    expect(extractClarifySuggestionsFromReply(reply)).toEqual([]);
  });
});
