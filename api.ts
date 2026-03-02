
import { GoogleGenAI } from "@google/genai";
import OpenAI from "openai";
import { ApiProvider, CustomModel } from './types';
import { Logger } from './logger';

// --- Configuration & Types ---

type AIProviderConfig = {
  provider?: ApiProvider;
  apiKey?: string;
  baseUrl?: string;
};

// External API base URLs for production/default
const PROVIDER_BASE_URLS: Record<string, string> = {
  openai: 'https://api.openai.com/v1',
  deepseek: 'https://api.deepseek.com/v1',
  anthropic: 'https://api.anthropic.com/v1',
  xai: 'https://api.x.ai/v1',
  mistral: 'https://api.mistral.ai/v1',
  custom: '', // User defined
};

const isDevelopment = import.meta.env?.MODE === 'development' || process.env.NODE_ENV === 'development';

// --- Unified Network Interceptor ---

// Global state for the interceptor
let activeBaseUrl: string | null = null;
let activeProvider: ApiProvider | null = null;

/**
 * Validates if a string is a valid absolute URL
 */
const isValidUrl = (url: string) => {
  try {
    const u = new URL(url);
    return u.protocol === 'http:' || u.protocol === 'https:';
  } catch {
    return false;
  }
};

/**
 * Configure the network layer with the current custom API settings.
 * This is called by the UI when settings change.
 */
export const setNetworkConfig = (baseUrl: string | null, provider: ApiProvider | null = null) => {
  const trimmed = baseUrl ? baseUrl.trim() : null;
  
  // Basic validation to prevent "Invalid URL" crashes
  if (trimmed && !isValidUrl(trimmed)) {
    Logger.warn('Network', 'Invalid Base URL provided, ignoring', { baseUrl: trimmed });
    activeBaseUrl = null;
  } else {
    activeBaseUrl = trimmed;
    // Normalize (remove trailing slash)
    if (activeBaseUrl && activeBaseUrl.endsWith('/')) {
      activeBaseUrl = activeBaseUrl.slice(0, -1);
    }
  }
  
  activeProvider = provider;
  Logger.info('Network', 'Config updated', { activeBaseUrl, activeProvider });
};

// Store original fetch once and bind it to window to prevent illegal invocation errors
const originalFetch = window.fetch.bind(window);

// The unified proxy fetch function
const proxyFetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
  let urlString: string;
  if (typeof input === 'string') {
    urlString = input;
  } else if (input instanceof URL) {
    urlString = input.toString();
  } else {
    urlString = input.url;
  }

  // Scenario 1: Local Vite Proxy Request (OpenAI/Custom)
  if (urlString.includes('/custom-api')) {
    const headers = new Headers(init?.headers);
    if (!headers.has('X-Target-URL') && activeBaseUrl) {
      headers.set('X-Target-URL', activeBaseUrl);
    }
    
    Logger.debug('Network', `Proxying request via Vite`, { target: headers.get('X-Target-URL'), path: urlString });
    
    return originalFetch(input, {
      ...init,
      headers,
    });
  }

  // Scenario 2: Google Gemini Interception (Google GenAI SDK)
  // We intercept if we have a valid custom base URL either from headers or global state
  const reqHeaders = new Headers(init?.headers);
  const targetUrl = reqHeaders.get('X-Target-URL') || activeBaseUrl;

  if (urlString.includes('generativelanguage.googleapis.com') && targetUrl && isValidUrl(targetUrl)) {
    try {
      const url = new URL(urlString);
      const customUrl = new URL(targetUrl);
      
      // Update basic parts
      url.protocol = customUrl.protocol;
      url.host = customUrl.host;
      url.port = customUrl.port;
      
      // Smart path merging
      if (customUrl.pathname !== '/' && customUrl.pathname.length > 1) {
        let prefix = customUrl.pathname.endsWith('/') ? customUrl.pathname.slice(0, -1) : customUrl.pathname;
        
        // Ensure we don't duplicate the version part if it's already in the custom URL
        if (url.pathname.startsWith(prefix)) {
           // Version already present
        } else {
           url.pathname = prefix + url.pathname;
        }
      }

      // Authentication Transformation for LiteLLM and other proxies
      const newHeaders = new Headers(init?.headers);
      const googApiKey = newHeaders.get('x-goog-api-key');
      
      // If we have a key, ensure it's in Authorization header as well
      // This solves the LiteLLM "expected to start with sk-" and missing auth header issues
      if (googApiKey) {
        if (!newHeaders.has('Authorization')) {
          newHeaders.set('Authorization', `Bearer ${googApiKey}`);
        }
      }

      Logger.debug('Network', 'Redirecting Gemini Request', { 
        original: urlString, 
        new: url.toString(),
        authHeader: newHeaders.has('Authorization')
      });
      
      return originalFetch(url.toString(), {
        ...init,
        headers: newHeaders
      });
    } catch (e) {
      Logger.warn('Network', 'Failed to rewrite Google URL', { 
        error: e instanceof Error ? e.message : String(e),
        targetUrl 
      });
    }
  }

  return originalFetch(input, init);
};

// Apply the interceptor safely
try {
  window.fetch = proxyFetch;
} catch (e) {
  Logger.warn('Network', 'Direct override failed, using property definition');
  Object.defineProperty(window, 'fetch', { value: proxyFetch, writable: true, configurable: true });
}

// --- Helper Functions ---

export const findCustomModel = (modelName: string, customModels?: CustomModel[]): CustomModel | undefined => {
  return customModels?.find(m => m.name === modelName);
};

export const getAIProvider = (model: string): ApiProvider => {
  if (model.startsWith('gpt-') || model.startsWith('o1-')) return 'openai';
  if (model.startsWith('deepseek-')) return 'deepseek';
  if (model.startsWith('claude-')) return 'anthropic';
  if (model.startsWith('grok-')) return 'xai';
  if (model.startsWith('mistral-') || model.startsWith('mixtral-')) return 'mistral';
  if (model === 'custom') return 'custom';
  return 'google';
};

// --- API Client Factory ---

export const getAI = (config?: AIProviderConfig) => {
  const provider = config?.provider || 'google';

  Logger.info('API', 'Initializing AI Client', { provider });

  // Priority: 1. Passed apiKey, 2. Fallback to process.env.API_KEY
  const apiKey = config?.apiKey || 
                 import.meta.env?.VITE_API_KEY || 
                 process.env.API_KEY;

  if (['openai', 'deepseek', 'custom', 'anthropic', 'xai', 'mistral'].includes(provider)) {
    const options: any = {
      apiKey: apiKey,
      dangerouslyAllowBrowser: true,
    };

    if (config?.baseUrl) {
      if (isDevelopment) {
        options.baseURL = `${window.location.origin}/custom-api`;
        options.defaultHeaders = { 'X-Target-URL': config.baseUrl };
      } else {
        options.baseURL = config.baseUrl; 
      }
    } else {
      const providerBaseUrl = PROVIDER_BASE_URLS[provider];
      if (isDevelopment && providerBaseUrl) {
         options.baseURL = `${window.location.origin}/custom-api`;
         options.defaultHeaders = { 'X-Target-URL': providerBaseUrl };
      } else if (providerBaseUrl) {
         options.baseURL = providerBaseUrl;
      }
    }

    return new OpenAI(options);
  } 
  else {
    return new GoogleGenAI({ apiKey: apiKey as string });
  }
};
