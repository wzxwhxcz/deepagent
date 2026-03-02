
import { ModelOption, ExpertResult, MessageAttachment } from '../../types';
import { getExpertSystemInstruction } from './prompts';
import { withRetry } from '../utils/retry';
import { generateContentStream as generateOpenAIStream } from './openaiClient';
import { Logger } from '../../logger';

const isGoogleProvider = (ai: any): boolean => {
  return ai?.models?.generateContentStream !== undefined;
};

export const streamExpertResponse = async (
  ai: any,
  model: ModelOption,
  expert: ExpertResult,
  context: string,
  attachments: MessageAttachment[],
  budget: number,
  enableSearch: boolean,
  showThoughts: boolean, // New parameter
  signal: AbortSignal,
  onChunk: (text: string, thought: string) => void
): Promise<void> => {
  const isGoogle = isGoogleProvider(ai);
  Logger.info('Expert', `Streaming response for ${expert.role}`, { prompt: expert.prompt, search: enableSearch, thoughts: showThoughts });

  if (isGoogle) {
    const contents: any = {
      role: 'user',
      parts: [{ text: expert.prompt }]
    };

    if (attachments.length > 0) {
      attachments.forEach(att => {
        contents.parts.push({
          inlineData: {
            mimeType: att.mimeType,
            data: att.data
          }
        });
      });
    }

    const config: any = {
      // Google models (Gemini 2.5/3.0) support native thinking via thinkingBudget.
      // 'includeThoughts' controls if we receive the thought text back.
      systemInstruction: getExpertSystemInstruction(expert.role, expert.description, context, false),
      temperature: expert.temperature,
      thinkingConfig: {
        thinkingBudget: budget,
        includeThoughts: showThoughts
      }
    };

    if (enableSearch) {
      config.tools = [{ googleSearch: {} }];
    }

    const streamResult = await withRetry(() => ai.models.generateContentStream({
      model: model,
      contents: contents,
      config: config
    }));

    try {
      for await (const chunk of (streamResult as any)) {
        if (signal.aborted) break;

        let chunkText = "";
        let chunkThought = "";

        if (chunk.candidates?.[0]?.content?.parts) {
          for (const part of chunk.candidates[0].content.parts) {
            // Check for native thought property
            if (part.thought) {
              chunkThought += (part.text || "");
            } else if (part.text) {
              chunkText += part.text;
            }
          }
          onChunk(chunkText, chunkThought);
        }
      }
    } catch (streamError) {
      Logger.error('Expert', `Stream interrupted for ${expert.role}`, streamError);
      throw streamError;
    }
  } else {
    let contentPayload: any = expert.prompt;
    const imageAttachments = attachments.filter(a => a.type === 'image');

    if (imageAttachments.length > 0) {
      contentPayload = [
        { type: 'text', text: expert.prompt }
      ];
      imageAttachments.forEach(att => {
        contentPayload.push({
          type: 'image_url',
          image_url: {
            url: `data:${att.mimeType};base64,${att.data}`
          }
        });
      });
    }

    const stream = generateOpenAIStream(ai, {
      model,
      // For OpenAI/Custom, we ONLY request explicit tags if showThoughts is true.
      // This prevents output pollution when thinking is disabled, and ensures tags exist when enabled.
      systemInstruction: getExpertSystemInstruction(expert.role, expert.description, context, showThoughts),
      content: contentPayload,
      temperature: expert.temperature,
      thinkingConfig: {
        thinkingBudget: budget,
        includeThoughts: showThoughts
      }
    });

    try {
      for await (const chunk of (stream as any)) {
        if (signal.aborted) break;

        onChunk(chunk.text, chunk.thought || '');
      }
    } catch (streamError) {
      Logger.error('Expert', `Stream interrupted for ${expert.role}`, streamError);
      throw streamError;
    }
  }
};
