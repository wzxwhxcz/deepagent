
import React, { useState, useEffect, useCallback } from 'react';
import { ModelOption, AppConfig, ChatMessage, MessageAttachment } from '../types';
import { STORAGE_KEYS, DEFAULT_CONFIG } from '../config';
import { useDeepThink } from './useDeepThink';
import { useChatSessions } from './useChatSessions';
import { setNetworkConfig } from '../api';

export const useAppLogic = () => {
  const { 
    sessions, 
    currentSessionId, 
    setCurrentSessionId,
    createSession, 
    updateSessionMessages, 
    deleteSession,
    getSession
  } = useChatSessions();

  const [isSidebarOpen, setIsSidebarOpen] = useState(true);
  const [isSettingsOpen, setIsSettingsOpen] = useState(false);
  const [focusTrigger, setFocusTrigger] = useState(0);

  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [query, setQuery] = useState('');

  const [config, setConfigState] = useState<AppConfig>(() => {
    const cached = localStorage.getItem(STORAGE_KEYS.SETTINGS);
    if (cached) {
      try {
        const parsed = JSON.parse(cached);
        // Ensure clean config without legacy providerKeys
        const { providerKeys, ...restParsed } = parsed; 
        return { ...DEFAULT_CONFIG, ...restParsed, customModels: parsed.customModels || [] };
      } catch (e) {
        return DEFAULT_CONFIG;
      }
    }
    return DEFAULT_CONFIG;
  });

  const setConfig = useCallback((update: AppConfig | ((prev: AppConfig) => AppConfig)) => {
    setConfigState(prev => {
      const next = typeof update === 'function' ? update(prev) : update;
      localStorage.setItem(STORAGE_KEYS.SETTINGS, JSON.stringify(next));
      return next;
    });
  }, []);

  const [selectedModel, setSelectedModel] = useState<ModelOption>(() => {
    const cached = localStorage.getItem(STORAGE_KEYS.MODEL);
    return (cached as ModelOption) || 'gemini-3-flash-preview';
  });

  const { 
    appState, managerAnalysis, experts, finalOutput, synthesisThoughts, groundingChunks,
    runDynamicDeepThink, stopDeepThink, resetDeepThink, processStartTime, processEndTime
  } = useDeepThink();

  useEffect(() => {
    setNetworkConfig(config.enableCustomApi ? (config.customBaseUrl || null) : null, config.apiProvider || null);
  }, [config.enableCustomApi, config.customBaseUrl, config.apiProvider]);

  useEffect(() => {
    localStorage.setItem(STORAGE_KEYS.MODEL, selectedModel);
  }, [selectedModel]);

  useEffect(() => {
    if (currentSessionId) {
      const session = getSession(currentSessionId);
      if (session) {
        setMessages(session.messages);
        setSelectedModel(session.model || 'gemini-3-flash-preview');
      }
    } else {
      setMessages([]);
    }
  }, [currentSessionId, getSession]);

  useEffect(() => {
    if (appState === 'completed') {
      const finalizedMessage: ChatMessage = {
        id: `ai-${Date.now()}`,
        role: 'model',
        content: finalOutput,
        analysis: managerAnalysis,
        experts: experts,
        synthesisThoughts: synthesisThoughts,
        groundingChunks: groundingChunks,
        isThinking: false,
        totalDuration: (processStartTime && processEndTime) ? (processEndTime - processStartTime) : undefined
      };
      
      const newMessages = [...messages, finalizedMessage];
      setMessages(newMessages);
      if (currentSessionId) updateSessionMessages(currentSessionId, newMessages);
      else createSession(newMessages, selectedModel);
      resetDeepThink();
      setFocusTrigger(v => v + 1);
    }
  }, [appState, finalOutput, managerAnalysis, experts, synthesisThoughts, groundingChunks, resetDeepThink, processStartTime, processEndTime, currentSessionId, messages, selectedModel, createSession, updateSessionMessages]);

  const handleRun = useCallback((attachments: MessageAttachment[] = []) => {
    if (!query.trim() && attachments.length === 0) return;
    const userMsg: ChatMessage = { id: `user-${Date.now()}`, role: 'user', content: query, attachments };
    const newMessages = [...messages, userMsg];
    setMessages(newMessages); 
    if (!currentSessionId) createSession(newMessages, selectedModel);
    else updateSessionMessages(currentSessionId, newMessages);
    runDynamicDeepThink(query, newMessages, selectedModel, config, false);
    setQuery('');
  }, [query, messages, currentSessionId, selectedModel, config, createSession, updateSessionMessages, runDynamicDeepThink]);

  const handleRetry = useCallback(() => {
    // Only valid if there are messages and the last one is user, or we are in error state with existing context
    // Actually, we use the current 'query' state if available, OR we assume the last user message in 'messages' is the prompt.
    // BUT runDynamicDeepThink needs the 'query' text explicitly.
    
    // Recovery logic: find last user message
    let lastUserMsg = messages[messages.length - 1];
    if (lastUserMsg.role === 'model') {
       // Should not happen if we are retrying a failed generation (model msg not created yet)
       lastUserMsg = messages[messages.length - 2];
    }
    
    if (lastUserMsg && lastUserMsg.role === 'user') {
        runDynamicDeepThink(lastUserMsg.content, messages, selectedModel, config, true);
    }
  }, [messages, selectedModel, config, runDynamicDeepThink]);

  const handleDeleteMessage = useCallback((id: string) => {
    const updated = messages.filter(m => m.id !== id);
    setMessages(updated);
    if (currentSessionId) updateSessionMessages(currentSessionId, updated);
  }, [messages, currentSessionId, updateSessionMessages]);

  const handleRegenerate = useCallback(() => {
    if (messages.length === 0) return;
    let lastUserIndex = -1;
    for (let i = messages.length - 1; i >= 0; i--) {
      if (messages[i].role === 'user') { lastUserIndex = i; break; }
    }
    if (lastUserIndex === -1) return;
    const historyToKeep = messages.slice(0, lastUserIndex + 1);
    const lastUserMsg = messages[lastUserIndex];
    setMessages(historyToKeep);
    if (currentSessionId) updateSessionMessages(currentSessionId, historyToKeep);
    runDynamicDeepThink(lastUserMsg.content, historyToKeep, selectedModel, config, false);
  }, [messages, currentSessionId, selectedModel, config, runDynamicDeepThink, updateSessionMessages]);

  const handleRegenerateMessage = useCallback((id: string) => {
    const msgIndex = messages.findIndex(m => m.id === id);
    if (msgIndex === -1) return;
    
    let userIndex = -1;
    if (messages[msgIndex].role === 'user') {
      userIndex = msgIndex;
    } else {
      for (let i = msgIndex - 1; i >= 0; i--) {
        if (messages[i].role === 'user') {
          userIndex = i;
          break;
        }
      }
    }
    
    if (userIndex === -1) return;
    
    const historyToKeep = messages.slice(0, userIndex + 1);
    const lastUserMsg = messages[userIndex];
    setMessages(historyToKeep);
    if (currentSessionId) updateSessionMessages(currentSessionId, historyToKeep);
    runDynamicDeepThink(lastUserMsg.content, historyToKeep, selectedModel, config, false);
  }, [messages, currentSessionId, selectedModel, config, runDynamicDeepThink, updateSessionMessages]);

  const handleEditMessage = useCallback((id: string, newContent: string) => {
    const msgIndex = messages.findIndex(m => m.id === id);
    if (msgIndex === -1) return;
    const historyToKeep = messages.slice(0, msgIndex);
    const editedMsg = { ...messages[msgIndex], content: newContent };
    const newHistory = [...historyToKeep, editedMsg];
    setMessages(newHistory);
    if (currentSessionId) updateSessionMessages(currentSessionId, newHistory);
    runDynamicDeepThink(newContent, newHistory, selectedModel, config, false);
  }, [messages, currentSessionId, selectedModel, config, runDynamicDeepThink, updateSessionMessages]);

  const handleNewChat = useCallback(() => {
    stopDeepThink(); setCurrentSessionId(null); setMessages([]); setQuery(''); resetDeepThink();
    setFocusTrigger(v => v + 1); if (window.innerWidth < 1024) setIsSidebarOpen(false);
  }, [stopDeepThink, setCurrentSessionId, resetDeepThink]);

  return {
    sessions, currentSessionId, messages, query, setQuery, selectedModel, setSelectedModel,
    config, setConfig, isSidebarOpen, setIsSidebarOpen, isSettingsOpen, setIsSettingsOpen,
    appState, managerAnalysis, experts, finalOutput, processStartTime, processEndTime,
    synthesisThoughts,
    handleRun, handleNewChat, handleSelectSession: (id: string) => { stopDeepThink(); resetDeepThink(); setCurrentSessionId(id); setFocusTrigger(v => v + 1); if (window.innerWidth < 1024) setIsSidebarOpen(false); },
    handleDeleteSession: (id: string, e: React.MouseEvent) => { e.stopPropagation(); deleteSession(id); if (currentSessionId === id) handleNewChat(); },
    handleDeleteMessage, handleRegenerate, handleRegenerateMessage, handleEditMessage, stopDeepThink, handleRetry, focusTrigger,
    resetDeepThink
  };
};
