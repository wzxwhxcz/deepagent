
export type LogLevel = 'INFO' | 'WARN' | 'ERROR' | 'DEBUG';

interface LogEntry {
  timestamp: string;
  level: LogLevel;
  category: string;
  message: string;
  data?: any;
}

// In-memory log storage
const logs: LogEntry[] = [];
const MAX_LOGS = 2000;

export const Logger = {
  log: (level: LogLevel, category: string, message: string, data?: any) => {
    const entry: LogEntry = {
      timestamp: new Date().toISOString(),
      level,
      category,
      message,
      data
    };
    
    logs.push(entry);
    if (logs.length > MAX_LOGS) logs.shift();
    
    // Echo to console for development
    // Safe check using optional chaining to prevent crash if import.meta.env is undefined
    const isDev = import.meta.env?.DEV;
    
    if (isDev) {
       // Minimal console noise in dev, full detail in internal log
       if (level === 'ERROR') console.error(`[${category}] ${message}`, data);
       else if (level === 'WARN') console.warn(`[${category}] ${message}`, data);
    }
  },

  info: (category: string, message: string, data?: any) => Logger.log('INFO', category, message, data),
  warn: (category: string, message: string, data?: any) => Logger.log('WARN', category, message, data),
  error: (category: string, message: string, data?: any) => Logger.log('ERROR', category, message, data),
  debug: (category: string, message: string, data?: any) => Logger.log('DEBUG', category, message, data),
  
  getLogs: () => [...logs],
  
  clear: () => {
    logs.length = 0;
  },

  downloadLogs: () => {
    if (logs.length === 0) {
      alert("No logs to download.");
      return;
    }

    const textContent = logs.map(l => {
      let dataStr = '';
      if (l.data !== undefined) {
        try {
          // Pretty print JSON data
          const json = JSON.stringify(l.data, (key, value) => {
             if (key === 'inlineData' || key === 'data') return '[Base64 Data Truncated]'; // Avoid massive base64 strings in logs
             return value;
          }, 2);
          dataStr = `\nData: ${json}`;
        } catch (e) {
          dataStr = `\nData: [Circular/Unserializable Object]`;
        }
      }
      return `[${l.timestamp}] [${l.level}] [${l.category}] ${l.message}${dataStr}`;
    }).join('\n' + '-'.repeat(80) + '\n');
    
    const blob = new Blob([textContent], { type: 'text/plain' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `prisma-logs-${new Date().toISOString().replace(/[:.]/g, '-')}.txt`;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    URL.revokeObjectURL(url);
  }
};
