
import React from 'react';
import { RefreshCw, Search, Eye } from 'lucide-react';
import { AppConfig, ModelOption } from '../../types';
import { getValidThinkingLevels } from '../../config';
import LevelSelect from './LevelSelect';

interface ThinkingSectionProps {
  config: AppConfig;
  setConfig: (c: AppConfig | ((prev: AppConfig) => AppConfig)) => void;
  model: ModelOption;
}

const ThinkingSection = ({ config, setConfig, model }: ThinkingSectionProps) => {
  const validLevels = getValidThinkingLevels(model);
  const isGoogleModel = model.startsWith('gemini');

  return (
    <div className="border-t border-slate-100 pt-4 space-y-4">
      <div className="flex items-center justify-between">
        <h3 className="text-xs font-bold text-slate-400 uppercase tracking-wider">推理与工具</h3>
      </div>
       
       <div className="grid grid-cols-1 gap-2">
         {/* Recursive Loop Toggle */}
         <div className="p-3 bg-indigo-50 border border-indigo-100 rounded-xl flex items-center justify-between">
            <div className="flex items-center gap-2">
               <RefreshCw size={16} className="text-indigo-600" />
               <div>
                  <p className="text-sm font-medium text-indigo-900">递归优化 (Recursive)</p>
                  <p className="text-[10px] text-indigo-600/80">循环生成专家内容直到管理者满意。</p>
               </div>
            </div>
            <label className="relative inline-flex items-center cursor-pointer">
              <input 
                type="checkbox" 
                checked={config.enableRecursiveLoop ?? false} 
                onChange={(e) => setConfig(prev => ({ ...prev, enableRecursiveLoop: e.target.checked }))} 
                className="sr-only peer" 
              />
              <div className="w-9 h-5 bg-slate-300 peer-focus:outline-none rounded-full peer peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:start-[2px] after:bg-white after:border-gray-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-all peer-checked:bg-indigo-600"></div>
            </label>
         </div>

         {/* Show Thoughts Toggle */}
         <div className="p-3 bg-emerald-50 border border-emerald-100 rounded-xl flex items-center justify-between">
            <div className="flex items-center gap-2">
               <Eye size={16} className="text-emerald-600" />
               <div>
                  <p className="text-sm font-medium text-emerald-900">显示思维过程</p>
                  <p className="text-[10px] text-emerald-600/80">
                     {config.showThoughts ? "模型将输出详细的推理步骤。" : "模型将进行隐式推理（如果设置了预算），但不显示文本。"}
                  </p>
               </div>
            </div>
            <label className="relative inline-flex items-center cursor-pointer">
              <input 
                type="checkbox" 
                checked={config.showThoughts ?? true} 
                onChange={(e) => setConfig(prev => ({ ...prev, showThoughts: e.target.checked }))} 
                className="sr-only peer" 
              />
              <div className="w-9 h-5 bg-slate-300 peer-focus:outline-none rounded-full peer peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:start-[2px] after:bg-white after:border-gray-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-all peer-checked:bg-emerald-600"></div>
            </label>
         </div>

         {/* Google Grounding Toggle */}
         {isGoogleModel && (
           <div className="p-3 bg-blue-50 border border-blue-100 rounded-xl flex items-center justify-between">
              <div className="flex items-center gap-2">
                 <Search size={16} className="text-blue-600" />
                 <div>
                    <p className="text-sm font-medium text-blue-900">搜索增强 (Grounding)</p>
                    <p className="text-[10px] text-blue-600/80">使用 Google 搜索获取最新事实信息。</p>
                 </div>
              </div>
              <label className="relative inline-flex items-center cursor-pointer">
                <input 
                  type="checkbox" 
                  checked={config.enableSearch ?? false} 
                  onChange={(e) => setConfig(prev => ({ ...prev, enableSearch: e.target.checked }))} 
                  className="sr-only peer" 
                />
                <div className="w-9 h-5 bg-slate-300 peer-focus:outline-none rounded-full peer peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:start-[2px] after:bg-white after:border-gray-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-all peer-checked:bg-blue-600"></div>
              </label>
           </div>
         )}
       </div>

      <LevelSelect 
        label="管理者：规划深度" 
        value={config.planningLevel} 
        validLevels={validLevels}
        onChange={(v) => setConfig(prev => ({ ...prev, planningLevel: v }))}
        desc="控制初始查询分析和专家分配的思考深度。"
      />
      
      <LevelSelect 
        label="专家：执行深度" 
        value={config.expertLevel} 
        validLevels={validLevels}
        onChange={(v) => setConfig(prev => ({ ...prev, expertLevel: v }))}
        desc="决定每个专家角色在执行具体任务时的思考深度。"
      />
      
      <LevelSelect 
        label="管理者：汇总深度" 
        value={config.synthesisLevel} 
        validLevels={validLevels}
        onChange={(v) => setConfig(prev => ({ ...prev, synthesisLevel: v }))}
        desc="控制将所有专家结果汇总成最终答案时的思考深度。"
      />
    </div>
  );
};

export default ThinkingSection;
