
import { useCallback, useState } from 'react';
import { getAI, getAIProvider, findCustomModel } from '../api';
import { getThinkingBudget } from '../config';
import { AppConfig, ModelOption, ExpertResult, ChatMessage, MessageAttachment } from '../types';
import { Logger } from '../logger';

import { executeManagerAnalysis, executeManagerReview } from '../services/deepThink/manager';
import { streamExpertResponse } from '../services/deepThink/expert';
import { streamSynthesisResponse } from '../services/deepThink/synthesis';
import { useDeepThinkState } from './useDeepThinkState';

export const useDeepThink = () => {
  const {
    appState, setAppState,
    managerAnalysis, setManagerAnalysis,
    experts, expertsDataRef,
    finalOutput, setFinalOutput,
    synthesisThoughts, setSynthesisThoughts,
    processStartTime, setProcessStartTime,
    processEndTime, setProcessEndTime,
    abortControllerRef,
    resetDeepThink,
    stopDeepThink,
    updateExpertAt,
    setInitialExperts,
    appendExperts
  } = useDeepThinkState();

  const [groundingChunks, setGroundingChunks] = useState<any[]>([]);

  /**
   * Orchestrates a single expert's lifecycle (Start -> Stream -> End)
   */
  const runExpertLifecycle = async (
    expert: ExpertResult,
    globalIndex: number,
    ai: any,
    model: ModelOption,
    context: string,
    attachments: MessageAttachment[],
    budget: number,
    enableSearch: boolean,
    showThoughts: boolean,
    signal: AbortSignal
  ): Promise<ExpertResult> => {
    if (signal.aborted) return expert;

    const startTime = Date.now();
    updateExpertAt(globalIndex, { status: 'thinking', startTime });
    Logger.info('Orchestrator', `Starting Expert: ${expert.role}`, { globalIndex, role: expert.role });

    try {
      let fullContent = "";
      let fullThoughts = "";

      await streamExpertResponse(
        ai,
        model,
        expert,
        context,
        attachments,
        budget,
        enableSearch,
        showThoughts,
        signal,
        (textChunk, thoughtChunk) => {
          fullContent += textChunk;
          fullThoughts += thoughtChunk;
          updateExpertAt(globalIndex, { thoughts: fullThoughts, content: fullContent });
        }
      );
      
      if (signal.aborted) {
        Logger.info('Orchestrator', `Expert aborted: ${expert.role}`);
        return expertsDataRef.current[globalIndex];
      }

      updateExpertAt(globalIndex, { status: 'completed', endTime: Date.now() });
      Logger.info('Orchestrator', `Expert completed: ${expert.role}`, { duration: Date.now() - startTime });
      return expertsDataRef.current[globalIndex];

    } catch (error: any) {
       Logger.error('Orchestrator', `Expert failed: ${expert.role}`, error);
       if (!signal.aborted) {
           let errorMessage = "An unexpected error occurred.";
           if (error instanceof Error) {
               errorMessage = error.message;
           } else if (typeof error === 'string') {
               errorMessage = error;
           } else if (error && typeof error === 'object') {
               errorMessage = JSON.stringify(error, null, 2);
           }

           updateExpertAt(globalIndex, { 
             status: 'error', 
             content: `**Error:** ${errorMessage}\n\nPlease check your API Key and connection settings in Configuration.`, 
             endTime: Date.now() 
           });
       }
       return expertsDataRef.current[globalIndex];
    }
  };

  /**
   * Main Orchestration logic
   */
  const runDynamicDeepThink = async (
    query: string, 
    history: ChatMessage[],
    model: ModelOption, 
    config: AppConfig,
    isResume: boolean = false
  ) => {
    if (!query.trim() && (!history.length || !history[history.length - 1].attachments?.length)) return;

    Logger.info('System', isResume ? 'Resuming DeepThink session' : 'Starting new DeepThink session', { model });

    if (!isResume) {
        if (abortControllerRef.current) abortControllerRef.current.abort();
        abortControllerRef.current = new AbortController();
        
        // Reset UI state
        setAppState('analyzing');
        setManagerAnalysis(null);
        setInitialExperts([]);
        setFinalOutput('');
        setSynthesisThoughts('');
        setGroundingChunks([]);
        setProcessStartTime(Date.now());
        setProcessEndTime(null);
    } else {
        if (!abortControllerRef.current || abortControllerRef.current.signal.aborted) {
             abortControllerRef.current = new AbortController();
        }
    }
    
    const signal = abortControllerRef.current!.signal;
    
    try {
      const customModelConfig = findCustomModel(model, config.customModels);
      const provider = customModelConfig?.provider || getAIProvider(model);
      const enableSearch = !!config.enableSearch && provider === 'google';
      const showThoughts = config.showThoughts ?? true;

      const ai = getAI({
        provider,
        apiKey: customModelConfig?.apiKey || config.customApiKey,
        baseUrl: customModelConfig?.baseUrl || config.customBaseUrl,
      });

      // Get the last message (which is the user's current query) to retrieve attachments
      const lastMessage = history[history.length - 1];
      const currentAttachments = lastMessage.role === 'user' ? (lastMessage.attachments || []) : [];

      const recentHistory = history.slice(0, -1).slice(-5).map(msg => 
        `${msg.role === 'user' ? 'User' : 'Model'}: ${msg.content}`
      ).join('\n');

      // --- Phase 1: Planning & Initial Experts ---
      if (!managerAnalysis) {
          Logger.info('Phase', 'Phase 1: Manager Analysis Started');
          setAppState('analyzing');
          
          const analysisJson = await executeManagerAnalysis(
            ai, 
            model, 
            query, 
            recentHistory,
            currentAttachments,
            getThinkingBudget(config.planningLevel, model)
          ).catch(e => {
            Logger.error('Phase', 'Manager Analysis Failed', e);
            throw e; // Re-throw to be caught by global error handler
          });

          if (signal.aborted) return;
          setManagerAnalysis(analysisJson);
          Logger.info('Phase', 'Manager Analysis Complete', analysisJson);

          const primaryExpert: ExpertResult = {
            id: 'expert-0',
            role: "Primary Responder",
            description: "Directly addresses the user's original query.",
            temperature: 1, 
            prompt: query, 
            status: 'pending',
            round: 1
          };
          
          const round1Experts: ExpertResult[] = (analysisJson.experts || []).map((exp, idx) => ({
            ...exp,
            id: `expert-r1-${idx + 1}`,
            status: 'pending',
            round: 1
          }));

          setInitialExperts([primaryExpert, ...round1Experts]);
      }

      // --- Phase 2: Run Pending Experts (Resume Support) ---
      // Check existing experts in ref (which now includes newly added ones from Phase 1 if that just ran)
      const currentExperts = expertsDataRef.current;
      const pendingOrErrorExperts = currentExperts
         .map((e, idx) => ({ ...e, originalIndex: idx }))
         .filter(e => e.status === 'pending' || e.status === 'error' || e.status === 'thinking');

      if (pendingOrErrorExperts.length > 0) {
          setAppState('experts_working');
          const tasks = pendingOrErrorExperts.map(exp => 
            runExpertLifecycle(
                exp, 
                exp.originalIndex, 
                ai, 
                model, 
                recentHistory, 
                currentAttachments,
                getThinkingBudget(config.expertLevel, model), 
                enableSearch, 
                showThoughts,
                signal
            )
          );
          await Promise.all(tasks);
      }
      
      if (signal.aborted) return;
      
      // Stop if any expert failed even after retry attempt
      if (expertsDataRef.current.some(e => e.status === 'error')) {
          setAppState('error');
          return;
      }

      // --- Phase 3: Recursive Loop (Optional) ---
      const MAX_ROUNDS = 2; 
      // Determine current round from experts
      let currentRound = expertsDataRef.current.reduce((max, e) => Math.max(max, e.round || 1), 1);
      
      let loopActive = (config.enableRecursiveLoop ?? false) && currentRound < MAX_ROUNDS;

      // If we are resuming, and we are in the middle of a loop, or need to start a loop
      // We check if all experts for currentRound are completed.
      const expertsForCurrentRound = expertsDataRef.current.filter(e => (e.round || 1) === currentRound);
      const allCurrentRoundExpertsDone = expertsForCurrentRound.every(e => e.status === 'completed');

      if (loopActive && allCurrentRoundExpertsDone) {
          // Check if we should review
          // If we haven't already generated the NEXT round, we should do review.
          // How do we know if we did review? We check if round < max and we have no experts for round+1
          const nextRoundExperts = expertsDataRef.current.filter(e => (e.round || 1) > currentRound);
          
          if (nextRoundExperts.length === 0) {
              Logger.info('Phase', `Starting Recursive Review for Round ${currentRound}`);
              setAppState('reviewing');

              try {
                const reviewResult = await executeManagerReview(
                  ai, model, query, expertsDataRef.current,
                  getThinkingBudget(config.planningLevel, model)
                );
                
                Logger.info('Phase', 'Review Result', reviewResult);
                if (signal.aborted) return;

                if (!reviewResult.satisfied) {
                   const nextRoundNum = currentRound + 1;
                   const newExperts = (reviewResult.refined_experts || []).map((exp, idx) => ({
                      ...exp, id: `expert-r${nextRoundNum}-${idx}`, status: 'pending' as const, round: nextRoundNum
                   }));

                   if (newExperts.length > 0) {
                       const startIndex = expertsDataRef.current.length;
                       appendExperts(newExperts);
                       setAppState('experts_working');

                       const nextRoundTasks = newExperts.map((exp, idx) => 
                          runExpertLifecycle(exp, startIndex + idx, ai, model, recentHistory, currentAttachments,
                             getThinkingBudget(config.expertLevel, model), enableSearch, showThoughts, signal)
                       );

                       await Promise.all(nextRoundTasks);
                       
                       if (expertsDataRef.current.some(e => e.status === 'error')) {
                          setAppState('error');
                          return;
                       }
                   }
                } else {
                    Logger.info('Phase', 'Manager Satisfied. Exiting loop.');
                }
              } catch (reviewError) {
                Logger.error('Phase', "Review round error:", reviewError);
                // On review error, we can either stop or proceed to synthesis. 
                // Let's stop and allow retry.
                throw reviewError;
              }
          }
      }
      
      if (signal.aborted) return;

      // --- Phase 4: Synthesis ---
      // Only if not already synthesized or if explicitly retrying synthesis (finalOutput is empty or error)
      if (!finalOutput || isResume) {
          Logger.info('Phase', 'Starting Synthesis');
          setAppState('synthesizing');

          let fullFinalText = '';
          let fullFinalThoughts = '';

          try {
            await streamSynthesisResponse(
              ai, model, query, recentHistory, expertsDataRef.current,
              currentAttachments,
              getThinkingBudget(config.synthesisLevel, model), 
              enableSearch,
              showThoughts,
              signal,
              (textChunk, thoughtChunk) => {
                  fullFinalText += textChunk;
                  fullFinalThoughts += thoughtChunk;
                  setFinalOutput(fullFinalText);
                  setSynthesisThoughts(fullFinalThoughts);
              },
              (metadata) => {
                if (metadata.groundingChunks) {
                  setGroundingChunks(metadata.groundingChunks);
                }
              }
            );
            Logger.info('Phase', 'Synthesis Complete');
          } catch (synthesisError: any) {
            Logger.error('Phase', "Synthesis error:", synthesisError);
            throw synthesisError;
          }
      }

      if (!signal.aborted) {
        setAppState('completed');
        setProcessEndTime(Date.now());
      }

    } catch (e: any) {
      if (!signal.aborted) {
        Logger.error('System', "Global DeepThink Error", e);
        // Instead of completing with error text, set Error state to allow Retry
        setAppState('error');
        // Do NOT overwrite finalOutput with error message to preserve partial results or allow clean retry
      }
    } finally {
       if (!isResume) abortControllerRef.current = null;
    }
  };

  return {
    appState,
    managerAnalysis,
    experts,
    finalOutput,
    synthesisThoughts,
    groundingChunks,
    runDynamicDeepThink,
    stopDeepThink,
    resetDeepThink,
    processStartTime,
    processEndTime
  };
};
