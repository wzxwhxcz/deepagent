import OpenAI from "openai";
import { ModelOption } from '../../types';
import { withRetry } from '../utils/retry';

export interface OpenAIStreamChunk {
  text: string;
  thought?: string;
}

export interface OpenAIConfig {
  model: ModelOption;
  systemInstruction?: string;
  content: string | Array<any>;
  temperature?: number;
  responseFormat?: 'text' | 'json_object';
  thinkingConfig?: {
    includeThoughts: boolean;
    thinkingBudget: number;
  };
}

const parseThinkingTokens = (text: string): { thought: string; text: string } => {
  const thinkPattern = /<thinking>([\s\S]*?)<\/thinking>/g;
  let thought = '';
  let cleanText = text;

  const matches = text.matchAll(thinkPattern);
  for (const match of matches) {
    thought += match[1];
  }

  cleanText = text.replace(thinkPattern, '');

  return { thought: thought.trim(), text: cleanText.trim() };
};

export const generateContent = async (
  ai: OpenAI,
  config: OpenAIConfig
): Promise<{ text: string; thought?: string }> => {
  const messages: Array<OpenAI.Chat.ChatCompletionMessageParam> = [];

  if (config.systemInstruction) {
    messages.push({
      role: 'system',
      content: config.systemInstruction
    });
  }

  messages.push({
    role: 'user',
    content: config.content as any
  });

  const requestOptions: any = {
    model: config.model,
    messages,
  };

  if (!config.model.includes('deepseek-reasoner')) {
    requestOptions.temperature = config.temperature;
  }

  if (config.responseFormat === 'json_object' && !config.model.includes('deepseek-reasoner')) {
    requestOptions.response_format = { type: 'json_object' };
  }

  try {
    // Fix: Cast response to any to resolve TS error on choices property
    const response: any = await withRetry(() => ai.chat.completions.create(requestOptions));
    const content = response.choices[0]?.message?.content || '';
    const reasoningContent = response.choices[0]?.message?.reasoning_content || '';

    if (config.thinkingConfig?.includeThoughts) {
      if (reasoningContent) {
        return { text: content, thought: reasoningContent };
      }
      const { thought, text } = parseThinkingTokens(content);
      return { text, thought };
    }

    return { text: content };
  } catch (error) {
    console.error('OpenAI generateContent error:', error);
    throw error;
  }
};

export async function* generateContentStream(
  ai: OpenAI,
  config: OpenAIConfig
): AsyncGenerator<OpenAIStreamChunk, void, unknown> {
  const messages: Array<OpenAI.Chat.ChatCompletionMessageParam> = [];

  if (config.systemInstruction) {
    messages.push({
      role: 'system',
      content: config.systemInstruction
    });
  }

  messages.push({
    role: 'user',
    content: config.content as any
  });

  const requestOptions: any = {
    model: config.model,
    messages,
    stream: true,
  };

  if (!config.model.includes('deepseek-reasoner')) {
    requestOptions.temperature = config.temperature;
  }

  const stream = await withRetry(() => ai.chat.completions.create(requestOptions) as any);

  let accumulatedText = '';
  let inThinking = false;
  let currentThought = '';
  let hasNativeReasoning = false;

  for await (const chunk of (stream as any)) {
    // Explicitly cast chunk to any to resolve "choices" not found on unknown type
    const delta = (chunk as any).choices[0]?.delta?.content || '';
    const reasoningDelta = (chunk as any).choices[0]?.delta?.reasoning_content || '';

    if (reasoningDelta) {
      hasNativeReasoning = true;
      yield { text: '', thought: reasoningDelta };
    }

    if (!delta) continue;

    accumulatedText += delta;

    if (config.thinkingConfig?.includeThoughts && !hasNativeReasoning) {
      if (delta.includes('<thinking>')) {
        inThinking = true;
        continue;
      }

      if (inThinking) {
        if (delta.includes('</thinking>')) {
          inThinking = false;
          const parts = delta.split('</thinking>', 2);
          currentThought += parts[0];

          if (currentThought.trim()) {
            yield { text: '', thought: currentThought };
            currentThought = '';
          }

          if (parts[1]) {
            yield { text: parts[1], thought: '' };
          }
        } else {
          currentThought += delta;
          if (currentThought.length > 100) {
            yield { text: '', thought: currentThought };
            currentThought = '';
          }
        }
      } else {
        yield { text: delta, thought: '' };
      }
    } else {
      yield { text: delta, thought: '' };
    }
  }

  if (currentThought.trim()) {
    yield { text: '', thought: currentThought };
  }
}