import { describe, expect, it } from 'vitest';
import {
  fileAcceptForModel,
  isLikelyImageAttachmentName,
  modelSupportsFileInput,
  modelSupportsImageInput,
  shouldBlockImageAttachmentsForModel,
} from '../modelCapabilities';

describe('chat model capabilities', () => {
  it('detects image attachment names', () => {
    expect(isLikelyImageAttachmentName('photo.PNG')).toBe(true);
    expect(isLikelyImageAttachmentName('notes.pdf')).toBe(false);
  });

  it('treats DeepSeek-like models as text-only for images', () => {
    expect(modelSupportsImageInput({ provider: 'deepseek', model: 'v4' })).toBe(false);
    expect(modelSupportsImageInput({ provider: 'openai', model: 'gpt-4o' })).toBe(true);
  });

  it('lets explicit vision capability override provider heuristics', () => {
    expect(modelSupportsImageInput({ provider: 'deepseek', model: 'vision', capabilities: { vision: true } })).toBe(
      true,
    );
  });

  it('honors explicit non-vision capability metadata', () => {
    expect(modelSupportsImageInput({ provider: 'other', model: 'text', capabilities: { vision: false } })).toBe(false);
    expect(
      modelSupportsImageInput({ provider: 'other', model: 'text', capabilities: { vision: true, text_only: true } }),
    ).toBe(false);
  });

  it('blocks image attachments only for text-only models', () => {
    const attachments = [{ id: 'a1', name: 'image.png', progress: 1 }];
    expect(shouldBlockImageAttachmentsForModel({ provider: 'deepseek', model: 'v4' }, attachments)).toBe(true);
    expect(shouldBlockImageAttachmentsForModel({ provider: 'openai', model: 'gpt-4o' }, attachments)).toBe(false);
  });

  it('uses attachment mime type when filename has no image extension', () => {
    const attachments = [{ id: 'a1', name: 'upload', mime_type: 'image/png', progress: 1 }];
    expect(shouldBlockImageAttachmentsForModel({ provider: 'deepseek', model: 'v4' }, attachments)).toBe(true);
  });

  it('allows document file uploads for DeepSeek and Qwen even when default file flag is false or text_only is true', () => {
    const deepseek = {
      provider: 'deepseek',
      model: 'deepseek-chat',
      capabilities: { text: true, vision: false, file: false, text_only: true },
    };
    const qwen = {
      provider: 'qwen',
      model: 'qwen3.5-35b-a3b',
      capabilities: { text: true, vision: false, file: false, text_only: false },
    };
    expect(modelSupportsFileInput(deepseek)).toBe(true);
    expect(modelSupportsFileInput(qwen)).toBe(true);
    expect(fileAcceptForModel(deepseek)).toContain('.pdf');
    expect(fileAcceptForModel(qwen)).toContain('.md');
    expect(
      modelSupportsFileInput({
        provider: 'custom',
        model: 'embed-only',
        capabilities: { text: false, vision: false, file: false },
      }),
    ).toBe(false);
  });
});
