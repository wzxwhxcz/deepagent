
import React, { useState } from 'react';
import { User, Sparkles, ChevronDown, ChevronRight, Copy, Check, Trash2, RotateCcw, Edit3, Save, X, ExternalLink } from 'lucide-react';
import MarkdownRenderer from './MarkdownRenderer';
import ProcessFlow from './ProcessFlow';
import { ChatMessage, MessageAttachment } from '../types';

interface ChatMessageItemProps {
  message: ChatMessage;
  isLast?: boolean;
  onDelete?: (id: string) => void;
  onRegenerate?: (id: string) => void;
  onEdit?: (id: string, content: string) => void;
}

const ChatMessageItem: React.FC<ChatMessageItemProps> = ({ message, isLast, onDelete, onRegenerate, onEdit }) => {
  const isUser = message.role === 'user';
  const [showThinking, setShowThinking] = useState(false);
  const [copied, setCopied] = useState(false);
  const [isEditing, setIsEditing] = useState(false);
  const [editValue, setEditValue] = useState(message.content);

  const hasThinkingData = message.analysis || (message.experts && message.experts.length > 0);
  const hasGrounding = message.groundingChunks && message.groundingChunks.length > 0;

  const handleCopy = () => {
    if (!message.content) return;
    navigator.clipboard.writeText(message.content);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };

  const handleSaveEdit = () => {
    if (editValue.trim() && editValue !== message.content) {
      onEdit?.(message.id, editValue);
    }
    setIsEditing(false);
  };

  return (
    <div className={`group w-full text-slate-800 ${isUser ? 'bg-transparent' : 'bg-transparent'}`}>
      <div className="max-w-6xl mx-auto px-4 py-8 flex gap-4 md:gap-6">
        <div className="flex-shrink-0 flex flex-col relative items-end">
          <div className={`w-8 h-8 rounded-full flex items-center justify-center border ${
            isUser ? 'bg-slate-100 border-slate-200' : 'bg-white border-blue-100 shadow-sm'
          }`}>
            {isUser ? <User size={16} className="text-slate-500" /> : <Sparkles size={16} className="text-blue-600" />}
          </div>
        </div>

        <div className="relative flex-1 min-w-0">
          <div className="flex items-center justify-between mb-1">
            <div className="font-semibold text-sm text-slate-900">{isUser ? '你' : 'Prisma'}</div>
            <div className="flex items-center gap-1 opacity-0 group-hover:opacity-100 transition-opacity">
              {isUser && !isEditing && (
                <button onClick={() => setIsEditing(true)} className="p-1.5 rounded-md text-slate-400 hover:text-blue-600 hover:bg-blue-50" title="编辑">
                  <Edit3 size={14} />
                </button>
              )}
              {!isUser && (
                <button 
                  onClick={() => onRegenerate?.(message.id)} 
                  className="p-1.5 rounded-md text-slate-400 hover:text-emerald-600 hover:bg-emerald-50 transition-colors" 
                  title="重新生成此对话"
                >
                  <RotateCcw size={14} className={isLast ? 'text-emerald-500' : ''} />
                </button>
              )}
              <button onClick={handleCopy} className={`p-1.5 rounded-md transition-all ${copied ? 'text-emerald-600 bg-emerald-50' : 'text-slate-400 hover:text-slate-600 hover:bg-slate-100'}`}>
                {copied ? <Check size={14} /> : <Copy size={14} />}
              </button>
              <button onClick={() => onDelete?.(message.id)} className="p-1.5 rounded-md text-slate-400 hover:text-red-600 hover:bg-red-50" title="删除">
                <Trash2 size={14} />
              </button>
            </div>
          </div>

          {!isUser && hasThinkingData && (
            <div className="mb-4">
              <button onClick={() => setShowThinking(!showThinking)} className="flex items-center gap-2 text-xs font-medium text-slate-500 hover:text-slate-800 bg-slate-50 hover:bg-slate-100 border border-slate-200 rounded-lg px-3 py-2 transition-colors">
                <span>
                  {message.isThinking 
                    ? "正在思考..." 
                    : (message.totalDuration 
                        ? `深度推理完成 (${(message.totalDuration / 1000).toFixed(1)}s)` 
                        : "查看推理过程")}
                </span>
                {showThinking ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
              </button>
              {showThinking && (
                <div className="mt-3 p-4 bg-white border border-slate-200 rounded-xl shadow-sm animate-in fade-in slide-in-from-top-2">
                  <ProcessFlow appState={message.isThinking ? 'experts_working' : 'completed'} managerAnalysis={message.analysis || null} experts={message.experts || []} defaultExpanded={true} />
                </div>
              )}
            </div>
          )}

          <div className="prose prose-slate max-w-none prose-p:leading-7">
            {isEditing ? (
              <div className="space-y-3">
                <textarea value={editValue} onChange={(e) => setEditValue(e.target.value)} className="w-full p-3 bg-white border border-blue-200 rounded-lg focus:ring-2 focus:ring-blue-500 outline-none text-slate-800 text-sm min-h-[100px] resize-y shadow-inner" />
                <div className="flex gap-2 justify-end">
                  <button onClick={() => setIsEditing(false)} className="flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium text-slate-500 hover:bg-slate-100 rounded-lg transition-colors">
                    <X size={14} /> 取消
                  </button>
                  <button onClick={handleSaveEdit} className="flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium bg-blue-600 text-white hover:bg-blue-700 rounded-lg transition-colors shadow-sm">
                    <Save size={14} /> 保存并提交
                  </button>
                </div>
              </div>
            ) : message.content ? (
              <MarkdownRenderer content={message.content} />
            ) : (
              message.isThinking && <span className="inline-block w-2 h-4 bg-blue-400 animate-pulse" />
            )}
          </div>

          {hasGrounding && (
            <div className="mt-6 pt-4 border-t border-slate-100">
              <h4 className="text-[10px] font-bold text-slate-400 uppercase tracking-widest mb-3 flex items-center gap-2"><ExternalLink size={10} /> 信息来源</h4>
              <div className="flex flex-wrap gap-2">
                {message.groundingChunks?.map((chunk, idx) => chunk.web && (
                  <a key={idx} href={chunk.web.uri} target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-2 px-3 py-1.5 bg-white border border-slate-200 rounded-lg text-xs font-medium text-slate-600 hover:border-blue-300 hover:text-blue-600 transition-all shadow-sm">
                    <span className="truncate max-w-[180px]">{chunk.web.title || chunk.web.uri}</span>
                    <ExternalLink size={10} className="opacity-40" />
                  </a>
                ))}
              </div>
            </div>
          )}
          
          {!isUser && message.synthesisThoughts && (
             <div className="mt-4 pt-4 border-t border-slate-100">
               <details className="group/thoughts" open={message.isThinking}>
                 <summary className="cursor-pointer list-none text-[10px] font-bold text-slate-400 hover:text-slate-600 flex items-center gap-1 uppercase tracking-widest">
                   <ChevronRight size={12} className="group-open/thoughts:rotate-90 transition-transform" /> 思考过程 (实时)
                 </summary>
                 <div className="mt-2 text-[11px] font-mono text-slate-500 bg-slate-50 p-3 rounded-xl border border-slate-100 whitespace-pre-wrap max-h-60 overflow-y-auto leading-relaxed">
                   {message.synthesisThoughts}
                 </div>
               </details>
             </div>
          )}
        </div>
      </div>
    </div>
  );
};

export default ChatMessageItem;
