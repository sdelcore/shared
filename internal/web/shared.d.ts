/** Shared static-site SDK, exposed as window.shared by /shared.js. */
declare global {
  const shared: SharedAPI;
  interface Window {
    shared: SharedAPI;
  }
}

export interface SharedDocument {
  id: string;
  createdAt: string;
  updatedAt: string;
  [key: string]: unknown;
}

export interface SharedCloseHandle {
  /** Stop this listener and prevent reconnect/replay callbacks. */
  close(): void;
}

export interface SharedCollection<T extends SharedDocument = SharedDocument> {
  create(data: Record<string, unknown>): Promise<T>;
  list(): Promise<T[]>;
  get(id: string): Promise<T>;
  update(id: string, data: Record<string, unknown>): Promise<T>;
  delete(id: string): Promise<{ deleted: true }>;
  /** Subscribe with named callbacks; replayed deletes contain only { id }. */
  subscribe(handlers: {
    onCreate?: (doc: T) => void;
    onUpdate?: (doc: T) => void;
    onDelete?: (doc: T | { id: string }) => void;
  }): SharedCloseHandle;
}

export interface SharedChatMessage {
  role: 'user' | 'assistant';
  content: string;
}

export interface SharedChatOptions {
  system?: string;
  model?: string;
  max_tokens?: number;
  stream?: boolean;
  onToken?: (token: string) => void;
}

export interface SharedImageOptions {
  prompt: string;
  model?: string;
  size?: string;
}

export interface SharedAPI {
  /** SDK contract version. */
  version: '1';
  db: {
    collection<T extends SharedDocument = SharedDocument>(name: string): SharedCollection<T>;
  };
  ai: {
    /** Pass a prompt string or message array, with options as the second positional argument. */
    chat(messages: string | SharedChatMessage[], opts?: SharedChatOptions): Promise<string>;
    /** Generate an image with positional prompt/options or an object containing prompt. */
    image(prompt: string, opts?: Omit<SharedImageOptions, 'prompt'>): Promise<{ url: string }>;
    image(options: SharedImageOptions): Promise<{ url: string }>;
  };
  uploads: {
    upload(file: Blob): Promise<{ url: string }>;
  };
  ws: {
    /** Arbitrary string names; omitted or empty channel selects "default". */
    channel(name?: string): {
      send(message: unknown): void;
      onMessage(listener: (message: unknown) => void): void;
      close(): void;
    };
  };
  identity(): Promise<{ email: string; name: string }>;
}

declare const shared: SharedAPI;
export default shared;
