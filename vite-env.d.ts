
interface ImportMetaEnv {
  readonly VITE_API_KEY?: string;
  readonly MODE: string;
  readonly DEV: boolean;
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}