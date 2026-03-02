
import React, { useState, useEffect } from 'react';
import { Bot, Loader2, CheckCircle2, X, BrainCircuit, MessageSquareText, Thermometer, Timer, Repeat } from 'lucide-react';
import MarkdownRenderer from './MarkdownRenderer';
import { ExpertResult } from '../types';

// Simple component to format milliseconds to ss.ms or mm:ss
const TimeDisplay = ({ start, end, status }: { start?: number, end?: number, status: string }) => {
  const [elapsed, setElapsed] = useState(0);

  useEffect(() => {
    let interval: any;
    
    // Update live timer
    if (status === 'thinking' && start) {
      // Calculate initial diff immediately
      setElapsed(Date.now() - start);
      interval = setInterval(() => {
        setElapsed(Date.now() - start);
      }, 100);
    } 
    // Show final duration
    else if ((status === 'completed' || status === 'error') && start && end) {
      setElapsed(end - start);
    } 
    else {
      setElapsed(0);
    }

    return () => clearInterval(interval);
  }, [status, start, end]);

  if (!start) return null;

  const seconds = (elapsed / 1000).toFixed(1);
  return (
    <div className="flex items-center gap-1 text-[10px] font-mono font-medium text-slate-500 bg-slate-100 px-1.5 py-0.5 rounded border border-slate-200">
      <Timer size={10} />
      <span>{seconds}秒</span>
    </div>
  );
};

const ExpertCard: React.FC<{ expert: ExpertResult }> = ({ expert }) => {
  const [view, setView] = useState<'thoughts' | 'output'>('output');
  
  const isWorking = expert.status === 'thinking';
  const isDone = expert.status === 'completed';
  const isPending = expert.status === 'pending';
  const isError = expert.status === 'error';
  const round = expert.round || 1;

  // Auto-switch to thoughts if that's all we have so far
  React.useEffect(() => {
    if (isWorking && expert.thoughts && !expert.content) {
      setView('thoughts');
    } else if (expert.content && view === 'thoughts' && !expert.thoughts) {
      setView('output');
    }
  }, [expert.thoughts, expert.content, isWorking]);

  return (
    <div className={`
      relative flex flex-col h-80 rounded-xl border transition-all duration-300 shadow-sm overflow-hidden
      ${isWorking ? 'border-blue-400 bg-white shadow-[0_0_15px_rgba(59,130,246,0.1)]' : ''}
      ${isDone ? 'border-emerald-400 bg-white' : ''}
      ${isPending ? 'border-slate-200 bg-slate-50/50' : ''}
      ${isError ? 'border-red-400 bg-red-50' : ''}
    `}>
      {/* Header */}
      <div className={`p-3 border-b flex items-start gap-3 ${isDone ? 'bg-emerald-50/30 border-emerald-100' : 'bg-slate-50/50 border-slate-100'}`}>
        <div className={`mt-0.5 p-1.5 rounded-lg ${isWorking ? 'bg-blue-100 text-blue-600' : (isError ? 'bg-red-100 text-red-600' : 'bg-slate-200 text-slate-600')}`}>
          <Bot size={18} />
        </div>
        <div className="flex-1 min-w-0">
          <div className="flex items-center justify-between mb-0.5">
            <div className="flex items-center gap-2">
               <h3 className="text-sm font-bold text-slate-800 leading-tight truncate">{expert.role}</h3>
               {round > 1 && (
                 <div className="flex items-center gap-0.5 px-1.5 py-0.5 rounded-md bg-indigo-100 text-indigo-700 text-[9px] font-bold uppercase tracking-wider border border-indigo-200">
                    <Repeat size={8} />
                    第 {round} 轮
                 </div>
               )}
            </div>
            
            {/* Timer for Expert */}
            <TimeDisplay start={expert.startTime} end={expert.endTime} status={expert.status} />
          </div>
          
          <div className="flex items-center gap-2">
            <p className="text-[10px] text-slate-500 truncate flex-1">{expert.description}</p>
            {expert.temperature !== undefined && (
              <div className="flex items-center gap-0.5 px-1.5 py-0.5 rounded-full bg-slate-200/50 border border-slate-200 text-[9px] font-mono text-slate-500 shrink-0" title={`采样温度: ${expert.temperature}`}>
                <Thermometer size={8} />
                <span>{expert.temperature}</span>
              </div>
            )}
          </div>
        </div>
        <div className="flex-shrink-0 pt-0.5">
          {isWorking && <Loader2 size={16} className="animate-spin text-blue-600" />}
          {isDone && <CheckCircle2 size={16} className="text-emerald-600" />}
          {isError && <X size={16} className="text-red-600" />}
        </div>
      </div>

      {/* Tabs */}
      {!isPending && (
        <div className="flex border-b border-slate-100 text-[10px] font-medium uppercase tracking-wider">
          <button 
            onClick={() => setView('thoughts')}
            className={`flex-1 py-2 flex items-center justify-center gap-1.5 transition-colors ${view === 'thoughts' ? 'bg-slate-100 text-slate-800 border-b-2 border-blue-500' : 'text-slate-400 hover:text-slate-600 hover:bg-slate-50'}`}
          >
            <BrainCircuit size={12} />
            推理过程
          </button>
          <button 
            onClick={() => setView('output')}
            className={`flex-1 py-2 flex items-center justify-center gap-1.5 transition-colors ${view === 'output' ? 'bg-white text-slate-800 border-b-2 border-emerald-500' : 'text-slate-400 hover:text-slate-600 hover:bg-slate-50'}`}
          >
            <MessageSquareText size={12} />
            输出结果
          </button>
        </div>
      )}
      
      {/* Content Area */}
      <div className="flex-1 overflow-y-auto p-4 custom-scrollbar bg-white">
        {isPending ? (
           <div className="h-full flex flex-col items-center justify-center text-slate-300">
             <Bot size={32} className="mb-2 opacity-50" />
             <span className="text-xs italic">等待分配任务...</span>
           </div>
        ) : (
          <>
            {view === 'thoughts' && (
              <div className="prose prose-xs max-w-none h-full">
                {expert.thoughts ? (
                  <MarkdownRenderer 
                    content={expert.thoughts} 
                    className="text-slate-500 font-mono text-[11px] leading-relaxed" 
                  />
                ) : (
                  <div className="h-full flex flex-col items-center justify-center text-slate-400 gap-2 min-h-[100px]">
                    {isWorking ? (
                      <>
                        <Loader2 size={20} className="animate-spin text-blue-400/70" />
                        <span className="text-[11px] italic">正在进行深度思考...</span>
                      </>
                    ) : (
                      <>
                         <BrainCircuit size={24} className="opacity-20" />
                         <span className="text-[11px] italic opacity-70">未记录显式思维过程 (直接输出结果)</span>
                      </>
                    )}
                  </div>
                )}
                {isWorking && expert.thoughts && <span className="inline-block w-1.5 h-3 ml-1 bg-blue-400 animate-pulse"/>}
              </div>
            )}
            
            {view === 'output' && (
              <div className="prose prose-sm max-w-none h-full">
                {expert.content ? (
                   <MarkdownRenderer 
                    content={expert.content} 
                    className="text-slate-700 text-xs leading-relaxed" 
                   />
                ) : (
                  <div className="h-full flex flex-col items-center justify-center text-slate-400 gap-2 min-h-[100px]">
                     {isWorking ? (
                        <>
                           <Loader2 size={20} className="animate-spin text-emerald-400/70" />
                           <span className="text-[11px] italic">正在生成回答...</span>
                        </>
                     ) : (
                        <span className="text-[11px] italic opacity-70">无内容输出</span>
                     )}
                  </div>
                )}
                 {isWorking && expert.content && <span className="inline-block w-1.5 h-3 ml-1 bg-emerald-400 animate-pulse"/>}
              </div>
            )}
          </>
        )}
      </div>
    </div>
  );
};

export default ExpertCard;
