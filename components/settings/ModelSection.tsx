
import React, { useState } from 'react';
import { Plus, Trash2, Bot, Key, Globe, ChevronDown, ChevronUp, Tag, AlertCircle } from 'lucide-react';
import { AppConfig, ApiProvider, CustomModel } from '../../types';

interface ModelSectionProps {
  config: AppConfig;
  setConfig: (c: AppConfig | ((prev: AppConfig) => AppConfig)) => void;
}

const ModelSection = ({ config, setConfig }: ModelSectionProps) => {
  const [newModelName, setNewModelName] = useState(''); 
  const [newDisplayName, setNewDisplayName] = useState(''); 
  const [newModelProvider, setNewModelProvider] = useState<ApiProvider>('custom');
  const [newModelApiKey, setNewModelApiKey] = useState('');
  const [newModelBaseUrl, setNewModelBaseUrl] = useState('');
  const [expandedModelId, setExpandedModelId] = useState<string | null>(null);

  const customModels = config.customModels || [];

  const handleAddModel = () => {
    if (!newModelName.trim()) return;

    const trimmedName = newModelName.trim();
    const trimmedDisplayName = newDisplayName.trim() || trimmedName;

    const existingCustomModel = customModels.find(m => m.name === trimmedName);
    if (existingCustomModel) {
      alert(`模型 ID "${trimmedName}" 已存在。请选择不同的 ID。`);
      return;
    }

    const newModel: CustomModel = {
      id: `custom-${Date.now()}-${Math.random().toString(36).substring(2, 9)}`,
      name: trimmedName,
      displayName: trimmedDisplayName,
      provider: newModelProvider,
      apiKey: newModelApiKey || undefined,
      baseUrl: newModelBaseUrl || undefined
    };

    setConfig(prev => ({
      ...prev,
      customModels: [...(prev.customModels || []), newModel]
    }));

    // Reset local inputs
    setNewModelName('');
    setNewDisplayName('');
    setNewModelApiKey('');
    setNewModelBaseUrl('');
  };

  const handleDeleteModel = (e: React.MouseEvent, modelId: string) => {
    e.preventDefault();
    e.stopPropagation();
    
    setConfig(prev => ({
      ...prev,
      customModels: (prev.customModels || []).filter(m => m.id !== modelId)
    }));

    if (expandedModelId === modelId) {
      setExpandedModelId(null);
    }
  };

  const handleUpdateModel = (modelId: string, updates: Partial<CustomModel>) => {
    setConfig(prev => ({
      ...prev,
      customModels: (prev.customModels || []).map(m =>
        m.id === modelId ? { ...m, ...updates } : m
      )
    }));
  };

  return (
    <div className="space-y-4 pt-1">
      <h3 className="text-xs font-bold text-slate-400 uppercase tracking-wider">自定义模型</h3>

      <div className="p-4 bg-slate-50 rounded-lg border border-slate-100 space-y-4">
        {/* Form to add new model */}
        <div className="space-y-3">
          <div className="flex items-center gap-2 text-[10px] text-amber-600 font-medium mb-1">
            <AlertCircle size={12} />
            <span>添加模型 ID 并在下方列表完成后点击“添加模型”。</span>
          </div>

          <div className="grid grid-cols-1 gap-3">
            <div className="space-y-2">
              <label className="text-sm font-medium text-slate-700 flex items-center gap-2">
                <Bot size={14} className="text-slate-400" />
                模型 ID (API 标识符)
              </label>
              <input
                type="text"
                placeholder="例如: gpt-4o / claude-3-opus"
                value={newModelName}
                onChange={(e) => setNewModelName(e.target.value)}
                className="w-full bg-white border border-slate-200 text-slate-800 text-sm rounded-lg focus:ring-blue-500 focus:border-blue-500 block p-2.5 outline-none"
              />
            </div>
            
            <div className="space-y-2">
              <label className="text-sm font-medium text-slate-700 flex items-center gap-2">
                <Tag size={14} className="text-slate-400" />
                显示名称
              </label>
              <input
                type="text"
                placeholder="例如: 生产用 GPT-4"
                value={newDisplayName}
                onChange={(e) => setNewDisplayName(e.target.value)}
                className="w-full bg-white border border-slate-200 text-slate-800 text-sm rounded-lg focus:ring-blue-500 focus:border-blue-500 block p-2.5 outline-none"
              />
            </div>
          </div>

          <div className="space-y-2">
            <label className="text-sm font-medium text-slate-700">提供商</label>
            <select
              value={newModelProvider}
              onChange={(e) => setNewModelProvider(e.target.value as ApiProvider)}
              className="w-full bg-white border border-slate-200 text-slate-800 text-sm rounded-lg focus:ring-blue-500 focus:border-blue-500 block p-2.5 outline-none"
            >
              <option value="openai">OpenAI</option>
              <option value="google">Google</option>
              <option value="deepseek">DeepSeek</option>
              <option value="anthropic">Anthropic</option>
              <option value="xai">xAI</option>
              <option value="mistral">Mistral</option>
              <option value="custom">自定义 (OpenAI 兼容)</option>
            </select>
          </div>

          <button
            type="button"
            onClick={handleAddModel}
            disabled={!newModelName.trim()}
            className="w-full flex items-center justify-center gap-2 px-4 py-2 bg-blue-600 hover:bg-blue-700 disabled:bg-slate-300 text-white text-sm font-medium rounded-lg transition-all shadow-md active:scale-95"
          >
            <Plus size={16} />
            添加模型
          </button>
        </div>

        {/* List of existing custom models */}
        {customModels.length > 0 && (
          <div className="border-t border-slate-200 pt-4">
            <div className="text-xs font-bold text-slate-400 uppercase tracking-tight mb-3">
              已保存的模型 ({customModels.length})
            </div>
            <div className="space-y-2">
              {customModels.map((model) => (
                <div
                  key={model.id}
                  className="bg-white rounded-lg border border-slate-200 hover:border-slate-300 transition-colors shadow-sm overflow-hidden"
                >
                  <div
                    className="flex items-center justify-between p-3 cursor-pointer select-none"
                    onClick={() => setExpandedModelId(expandedModelId === model.id ? null : model.id)}
                  >
                    <div className="flex-1 min-w-0">
                      <div className="text-sm font-bold text-slate-800 truncate">
                        {model.displayName || model.name}
                      </div>
                      <div className="text-[10px] text-slate-400 font-mono truncate">
                        {model.name} • {model.provider.toUpperCase()}
                      </div>
                    </div>
                    <div className="flex items-center gap-1">
                      <div className="p-1 text-slate-400">
                        {expandedModelId === model.id ? <ChevronUp size={16} /> : <ChevronDown size={16} />}
                      </div>
                      <button
                        type="button"
                        onClick={(e) => handleDeleteModel(e, model.id)}
                        className="p-1.5 text-slate-400 hover:text-red-600 hover:bg-red-50 rounded-lg transition-colors"
                      >
                        <Trash2 size={16} />
                      </button>
                    </div>
                  </div>

                  {expandedModelId === model.id && (
                    <div className="px-3 pb-3 pt-1 space-y-3 animate-in fade-in slide-in-from-top-2 duration-200 border-t border-slate-50 bg-slate-50/30">
                      <div className="space-y-1.5">
                        <label className="text-[10px] font-bold text-slate-500 uppercase flex items-center gap-1">
                          <Key size={10} />
                          专用 API 密钥 (可选)
                        </label>
                        <input
                          type="password"
                          placeholder="留空则使用全局设置"
                          value={model.apiKey || ''}
                          onChange={(e) => handleUpdateModel(model.id, { apiKey: e.target.value })}
                          className="w-full bg-white border border-slate-200 text-slate-800 text-xs rounded-lg block p-2 outline-none"
                        />
                      </div>

                      <div className="space-y-1.5">
                        <label className="text-[10px] font-bold text-slate-500 uppercase flex items-center gap-1">
                          <Globe size={10} />
                          API 地址 (Base URL)
                        </label>
                        <input
                          type="text"
                          placeholder="https://..."
                          value={model.baseUrl || ''}
                          onChange={(e) => handleUpdateModel(model.id, { baseUrl: e.target.value })}
                          className="w-full bg-white border border-slate-200 text-slate-800 text-xs rounded-lg block p-2 outline-none"
                        />
                      </div>
                    </div>
                  )}
                </div>
              ))}
            </div>
          </div>
        )}
      </div>
    </div>
  );
};

export default ModelSection;
