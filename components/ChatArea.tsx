
import React from 'react';
import { AlertCircle, RefreshCw, XCircle } from 'lucide-react';
import { ChatMessage, AppState, AnalysisResult, ExpertResult } from '../types';
import ChatMessageItem from './ChatMessage';
import ProcessFlow from './ProcessFlow';
import Logo from './Logo';
import MarkdownRenderer from './MarkdownRenderer';

interface ChatAreaProps {
  messages: ChatMessage[];
  appState: AppState;
  managerAnalysis: AnalysisResult | null;
  experts: ExpertResult[];
  finalOutput: string;
  synthesisThoughts?: string;
  processStartTime: number | null;
  processEndTime: number | null;
  onDeleteMessage?: (id: string) => void;
  onRegenerate?: (id: string) => void;
  onEditMessage?: (id: string, content: string) => void;
  onRetry?: () => void;
  onReset?: () => void;
}

const ChatArea = ({
  messages, appState, managerAnalysis, experts, finalOutput, synthesisThoughts, processStartTime, processEndTime,
  onDeleteMessage, onRegenerate, onEditMessage, onRetry, onReset
}: ChatAreaProps) => {
  const isIdle = messages.length === 0 && appState === 'idle';
  const isError = appState === 'error';

  return (
    <div className="flex-1 overflow-y-auto custom-scrollbar scroll-smooth">
      {isIdle ? (
        <div className="h-full flex flex-col items-center justify-center opacity-70 px-4 text-center">
          <Logo className="w-24 h-24 mb-6 drop-shadow-xl animate-pulse-slow" />
          <p className="text-xl font-bold text-slate-900">Prisma</p>
          <p className="text-sm text-slate-500 max-w-xs mt-2">深度多智能体推理系统。</p>
        </div>
      ) : (
        <div className="pb-40">
          {messages.map((msg, idx) => (
            <ChatMessageItem 
              key={msg.id} message={msg} isLast={idx === messages.length - 1} 
              onDelete={onDeleteMessage} onRegenerate={onRegenerate} onEdit={onEditMessage}
            />
          ))}

          {appState !== 'idle' && appState !== 'completed' && (
            <div className="group w-full bg-transparent text-slate-800">
              <div className="max-w-6xl mx-auto px-4 py-8 flex gap-6">
                <div className={`flex-shrink-0 w-8 h-8 rounded-full border shadow-sm flex items-center justify-center ${isError ? 'bg-red-50 border-red-200' : 'bg-white border-blue-200'}`}>
                   {isError ? (
                     <AlertCircle size={16} className="text-red-500" />
                   ) : (
                     <div className="animate-spin w-4 h-4 border-2 border-blue-600 border-t-transparent rounded-full"></div>
                   )}
                </div>
                <div className="flex-1 min-w-0">
                  <div className="font-semibold text-sm text-slate-900 mb-2">Prisma</div>
                  <div className={`mb-4 bg-white border rounded-xl p-4 shadow-sm ${isError ? 'border-red-100' : 'border-blue-100'}`}>
                    <ProcessFlow appState={appState} managerAnalysis={managerAnalysis} experts={experts} processStartTime={processStartTime} processEndTime={processEndTime} />
                    
                    {isError && (
                      <div className="mt-4 pt-4 border-t border-red-100 flex flex-col items-start gap-3">
                        <div className="text-xs text-red-600 font-medium">
                          流程遇到错误中断。您可以点击“重试”继续当前步骤，或“重置”取消当前生成。
                        </div>
                        <div className="flex items-center gap-2">
                           <button 
                             onClick={onRetry}
                             className="flex items-center gap-1.5 px-3 py-1.5 bg-blue-600 hover:bg-blue-700 text-white text-xs font-bold rounded-lg transition-colors shadow-sm"
                           >
                             <RefreshCw size={12} />
                             重试 (Continue)
                           </button>
                           <button 
                             onClick={onReset}
                             className="flex items-center gap-1.5 px-3 py-1.5 bg-white border border-slate-200 hover:bg-slate-50 text-slate-600 text-xs font-medium rounded-lg transition-colors"
                           >
                             <XCircle size={12} />
                             重置
                           </button>
                        </div>
                      </div>
                    )}
                  </div>
                  
                  {synthesisThoughts && !isError && (
                    <div className="mb-4 text-[11px] font-mono text-slate-400 bg-slate-50/50 p-3 rounded-xl border border-dashed border-slate-200 whitespace-pre-wrap italic">
                      {synthesisThoughts}
                    </div>
                  )}
                  
                  {/* Show partial output even if error/generating */}
                  {finalOutput && (
                    <div className="prose prose-slate max-w-none opacity-80">
                      <MarkdownRenderer content={finalOutput} />
                    </div>
                  )}
                </div>
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  );
};

export default ChatArea;
