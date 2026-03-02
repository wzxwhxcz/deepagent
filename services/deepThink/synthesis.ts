
import { ModelOption, ExpertResult, MessageAttachment } from '../../types';
import { getSynthesisPrompt, THINKING_INSTRUCTION } from './prompts';
import { withRetry } from '../utils/retry';
import { generateContentStream as generateOpenAIStream } from './openaiClient';
import { Logger } from '../../logger';

const isGoogleProvider = (ai: any): boolean => {
  return ai?.models?.generateContentStream !== undefined;
};

export const streamSynthesisResponse = async (
  ai: any,
  model: ModelOption,
  query: string,
  historyContext: string,
  expertResults: ExpertResult[],
  attachments: MessageAttachment[],
  budget: number,
  enableSearch: boolean,
  showThoughts: boolean, // New parameter
  signal: AbortSignal,
  onChunk: (text: string, thought: string) => void,
  onMetadata?: (metadata: any) => void
): Promise<void> => {
  const prompt = getSynthesisPrompt(historyContext, query, expertResults);
  const isGoogle = isGoogleProvider(ai);

  Logger.info('Synthesis', 'Generating final response', { expertCount: expertResults.length, search: enableSearch, thoughts: showThoughts });

  if (isGoogle) {
    const contents: any = { role: 'user', parts: [{ text: prompt }] };
    if (attachments.length > 0) {
      attachments.forEach(att => {
        contents.parts.push({ inlineData: { mimeType: att.mimeType, data: att.data } });
      });
    }
    const config: any = { 
      thinkingConfig: { 
        thinkingBudget: budget,
        includeThoughts: showThoughts 
      } 
    };
    if (enableSearch) config.tools = [{ googleSearch: {} }];

    const synthesisStream = await withRetry(() => ai.models.generateContentStream({
      model: model,
      contents: contents,
      config: config
    }));

    try {
      for await (const chunk of (synthesisStream as any)) {
        if (signal.aborted) break;
        
        let chunkText = "";
        let chunkThought = "";
        if (chunk.candidates?.[0]?.content?.parts) {
          for (const part of chunk.candidates[0].content.parts) {
            // Updated: Both part.thought and part.text can be thought if the part.thought is true
            if (part.thought) {
              chunkThought += (part.text || "");
            } else if (part.text) {
              chunkText += part.text;
            }
          }
          if (chunk.candidates?.[0]?.groundingMetadata) onMetadata?.(chunk.candidates[0].groundingMetadata);
          onChunk(chunkText, chunkThought);
        }
      }
    } catch (streamError) {
      Logger.error("Synthesis", "Stream interrupted", streamError);
      throw streamError;
    }
  } else {
    // For OpenAI/Custom, append the thinking instruction ONLY if showThoughts is true
    let textPayload = prompt;
    if (showThoughts) {
        textPayload += "\n" + THINKING_INSTRUCTION;
    }
    
    let contentPayload: any = textPayload;
    
    const imageAttachments = attachments.filter(a => a.type === 'image');
    if (imageAttachments.length > 0) {
      contentPayload = [{ type: 'text', text: textPayload }];
      imageAttachments.forEach(att => {
        contentPayload.push({ type: 'image_url', image_url: { url: `data:${att.mimeType};base64,${att.data}` } });
      });
    }
    const stream = generateOpenAIStream(ai, {
      model, systemInstruction: undefined, content: contentPayload, temperature: 0.7,
      thinkingConfig: { thinkingBudget: budget, includeThoughts: showThoughts }
    });
    try {
      for await (const chunk of (stream as any)) {
        if (signal.aborted) break;
        onChunk(chunk.text, chunk.thought || '');
      }
    } catch (streamError) {
      throw streamError;
    }
  }
};
