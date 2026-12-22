export interface QuotaBucket {
  key: string;
  label: string;
  percentage: number | null;
  resetText: string;
}

export interface AntigravityAccountDTO {
  id: string;
  email: string;
  tier: string;
  isCurrent: boolean;
  disabled: boolean;
  lastUpdated: string;
  lastSwitchedAt: string;
  tags: string[];
  note: string;
  projectId: string;
  error: string;
  warningKind?: string;
  warningTitle?: string;
  warningDetail?: string;
  validationUrl?: string;
  isForbidden?: boolean;
  isGcpTos?: boolean;
  quotaStale?: boolean;
  gemini5h: QuotaBucket;
  geminiWeekly: QuotaBucket;
  claude5h: QuotaBucket;
  claudeWeekly: QuotaBucket;
  credits: string;
}

export interface CodexAccountDTO {
  id: string;
  email: string;
  plan: string;
  isCurrent: boolean;
  disabled: boolean;
  lastUpdated: string;
  lastSwitchedAt: string;
  tags: string[];
  note: string;
  error: string;
  quota5h: QuotaBucket;
  quotaWeekly: QuotaBucket;
  authMode: string;
}

export interface SwitchHistoryEntryDTO {
  timestamp: string;
  platform: string;
  email: string;
  trigger: string;
  success: boolean;
  message: string;
}

export type AccountPool = Record<string, 'normal' | 'high' | 'low'>;

export interface PreferencesDTO {
  agPool?: AccountPool | null;
  codexPool?: AccountPool | null;
  theme: 'dark' | 'light';
  language: 'vi' | 'en' | 'zh';
  maskEmails: boolean;
  alwaysOnTop: boolean;
  agAutoSwitch: boolean;
  codexAutoSwitch: boolean;
  defaultTerminal: string;
}

export interface RecycledAccountDTO {
  id: string;
  platform: string;
  email: string;
  deletedAt: string;
}

export interface WakeupConfigDTO {
  enabled: boolean;
  intervalMinutes: number;
  lastRunAt: string;
}

export interface TokenUsageSummaryDTO {
  platform: string;
  range: string;
  inputTokens: number;
  reasoningTokens: number;
  outputTokens: number;
  cacheReadTokens: number;
  cacheWriteTokens: number;
  cacheTotal: number;
  cacheHitRate: number;
  totalTokens: number;
  turns: number;
  sessions: number;
  daily?: { date: string; label: string; totalTokens: number; turns: number }[];
  byModel: {
    model: string;
    inputTokens: number;
    reasoningTokens: number;
    outputTokens: number;
    cacheTotal: number;
    totalTokens: number;
    turns: number;
  }[];
  recentSessions: {
    id: string;
    model: string;
    updatedAt: string;
    inputTokens: number;
    outputTokens: number;
    cacheTotal: number;
    totalTokens: number;
    turns: number;
  }[];
  scannedAt: string;
}

export interface AntigravityDesktopSettingsDTO {
  antigravity_desktop_chinese_enabled: boolean;
  antigravity_desktop_layout: 'software_engineering' | 'knowledge_work';
  antigravity_desktop_permission: 'request_review' | 'default' | 'auto' | 'turbo';
  antigravity_desktop_quota_capsule_enabled: boolean;
}

export interface InstanceProfileDTO {
  id: string;
  platform: string;
  name: string;
  dataDir: string;
  bindAccount: string;
  extraArgs: string;
  isDefault: boolean;
  running: boolean;
  createdAt: string;
}

export interface WakeupTaskDTO {
  id: string;
  platform: string;
  name: string;
  enabled: boolean;
  triggerMode: 'scheduled' | 'quota_reset' | 'startup';
  intervalMinutes: number;
  model: string;
  prompt: string;
  accounts: string[];
  lastRunAt: string;
  lastStatus: string;
}

export interface AccountGroupDTO {
  id: string;
  platform: string;
  name: string;
  accounts: string[];
}

export interface CodexProviderDTO {
  id: string;
  name: string;
  baseUrl: string;
  apiKey: string;
  wireApi: string;
  enabled: boolean;
}

export interface WakeupHistoryDTO {
  timestamp: string;
  platform: string;
  taskName: string;
  status: string;
  detail: string;
}

export interface McpServerDTO {
  name: string;
  transport: 'stdio' | 'http';
  command?: string;
  args?: string[];
  url?: string;
  env?: Record<string, string>;
  targets: string[];
  lastTargets?: string[];
  enabled: boolean;
  source: string;
}

export interface OAuthStatusDTO {
  platform: string;
  status: 'idle' | 'pending' | 'success' | 'error';
  email?: string;
  message?: string;
  authUrl?: string;
  updatedAt: number;
}

export interface UpdateStatusDTO {
  status: 'idle' | 'checking' | 'available' | 'downloading' | 'installing' | 'up_to_date' | 'error';
  currentVersion: string;
  latestVersion?: string;
  releaseName?: string;
  releaseNotes?: string;
  releaseUrl?: string;
  assetName?: string;
  assetUrl?: string;
  checksumUrl?: string;
  progress: number;
  downloadedBytes: number;
  totalBytes: number;
  error?: string;
  checkedAt?: number;
}

export interface LogSnapshotDTO {
  ok: boolean;
  fileName: string;
  filePath: string;
  modifiedAt: string;
  files: string[];
  content: string;
  lineCount: number;
}

export interface AppStateDTO {
  version: string;
  gitCommit: string;
  agStoreDir: string;
  codexStoreDir: string;
  localEndpoint: string;
  agServerPort: number;
  agRecycleCount: number;
  codexRecycleCount: number;
  agSwitchCount: number;
  codexSwitchCount: number;
  ideOnline: boolean;
  cliOnline: boolean;
  codexDesktopOnline: boolean;
  codexCliOnline: boolean;
  availableTerminals?: string[];
  preferences: PreferencesDTO;
  antigravity: AntigravityAccountDTO[];
  codex: CodexAccountDTO[];
}

async function req<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    headers: { 'Content-Type': 'application/json' },
    ...init,
  });
  if (!res.ok) {
    const txt = await res.text();
    throw new Error(txt || `HTTP ${res.status}`);
  }
  return res.json();
}

export const api = {
  saveAccountPool: (platform: 'antigravity' | 'codex', members: AccountPool) =>
    req<{ ok: boolean }>('/api/account-pool', { method: 'POST', body: JSON.stringify({ platform, members }) }),
  getState: () => req<AppStateDTO>('/api/state'),
  updatePrefs: (patch: Partial<PreferencesDTO>) =>
    req<PreferencesDTO>('/api/preferences', { method: 'POST', body: JSON.stringify(patch) }),

  // Antigravity
  agRefreshAll: () => req<{ ok: boolean; message: string }>('/api/ag/refresh-all', { method: 'POST' }),
  agRefreshOne: (email: string) =>
    req<{ ok: boolean; message: string }>('/api/ag/refresh', { method: 'POST', body: JSON.stringify({ email }) }),
  agSwitch: (email: string) =>
    req<{ ok: boolean; message: string }>('/api/ag/switch', { method: 'POST', body: JSON.stringify({ email }) }),
  agToggleDisabled: (email: string, disabled: boolean) =>
    req<{ ok: boolean }>('/api/ag/toggle', { method: 'POST', body: JSON.stringify({ email, disabled }) }),
  agDelete: (email: string) =>
    req<{ ok: boolean }>('/api/ag/delete', { method: 'POST', body: JSON.stringify({ email }) }),
  agAddCurrent: () => req<{ ok: boolean; message: string }>('/api/ag/capture', { method: 'POST' }),
  agImportToken: (email: string, refreshToken: string) =>
    req<{ ok: boolean; message: string }>('/api/ag/import-token', {
      method: 'POST',
      body: JSON.stringify({ email, refreshToken }),
    }),
  agImportBatch: (raw: string) =>
    req<{ ok: boolean; message: string }>('/api/ag/import-batch', {
      method: 'POST',
      body: JSON.stringify({ raw }),
    }),
  agStartOAuth: (email?: string) =>
    req<{ ok: boolean; authUrl?: string; message: string }>('/api/ag/oauth', {
      method: 'POST',
      body: JSON.stringify({ email: email || '' }),
    }),
  getOAuthStatus: (platform: 'antigravity' | 'codex') =>
    req<OAuthStatusDTO>(`/api/oauth/status?platform=${platform}`),
  resetOAuthStatus: (platform: 'antigravity' | 'codex') =>
    req<{ ok: boolean }>(`/api/oauth/status?platform=${platform}`, { method: 'POST' }),
  agScanChrome: () =>
    req<{ ok: boolean; candidates: { email: string; hasToken: boolean; added: boolean }[] }>(
      '/api/ag/scan-chrome',
      { method: 'POST' },
    ),

  // Codex
  codexRefreshAll: () => req<{ ok: boolean; message: string }>('/api/codex/refresh-all', { method: 'POST' }),
  codexRefreshOne: (id: string) =>
    req<{ ok: boolean; message: string }>('/api/codex/refresh', { method: 'POST', body: JSON.stringify({ id }) }),
  codexSwitch: (id: string) =>
    req<{ ok: boolean; message: string }>('/api/codex/switch', { method: 'POST', body: JSON.stringify({ id }) }),
  codexToggleDisabled: (id: string, disabled: boolean) =>
    req<{ ok: boolean }>('/api/codex/toggle', { method: 'POST', body: JSON.stringify({ id, disabled }) }),
  codexDelete: (id: string) =>
    req<{ ok: boolean }>('/api/codex/delete', { method: 'POST', body: JSON.stringify({ id }) }),
  codexStartOAuth: () => req<{ ok: boolean; message: string }>('/api/codex/oauth', { method: 'POST' }),
  codexImportAuth: (rawJson: string) =>
    req<{ ok: boolean; message: string }>('/api/codex/import', { method: 'POST', body: JSON.stringify({ rawJson }) }),
  codexImportLocal: () => req<{ ok: boolean; message: string }>('/api/codex/import-local', { method: 'POST' }),
  agExport: (ids: string[]) =>
    req<{ ok: boolean; count: number; json: string }>('/api/ag/export', {
      method: 'POST',
      body: JSON.stringify({ ids }),
    }),
  codexExport: (ids: string[]) =>
    req<{ ok: boolean; count: number; json: string }>('/api/codex/export', {
      method: 'POST',
      body: JSON.stringify({ ids }),
    }),

  // Meta & History
  setTags: (platform: 'antigravity' | 'codex', id: string, tags: string[]) =>
    req<{ ok: boolean }>('/api/meta/tags', {
      method: 'POST',
      body: JSON.stringify({ platform, id, tags }),
    }),
  setNote: (platform: 'antigravity' | 'codex', id: string, note: string) =>
    req<{ ok: boolean }>('/api/meta/note', {
      method: 'POST',
      body: JSON.stringify({ platform, id, note }),
    }),
  getHistory: (platform: 'antigravity' | 'codex') =>
    req<{ ok: boolean; items: SwitchHistoryEntryDTO[] }>(`/api/history?platform=${platform}`),
  clearHistory: (platform: 'antigravity' | 'codex') =>
    req<{ ok: boolean }>('/api/history/clear', {
      method: 'POST',
      body: JSON.stringify({ platform }),
    }),

  // Recycle Bin & Wakeup
  listRecycleBin: (platform: 'antigravity' | 'codex') =>
    req<{ ok: boolean; items: RecycledAccountDTO[] }>(`/api/recycle-bin?platform=${platform}`),
  restoreRecycleItem: (id: string) =>
    req<{ ok: boolean; message: string }>('/api/recycle-bin/restore', {
      method: 'POST',
      body: JSON.stringify({ id }),
    }),
  purgeRecycleItem: (payload: { id?: string; platform?: string; emptyAll?: boolean }) =>
    req<{ ok: boolean }>('/api/recycle-bin/purge', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getWakeup: (platform: 'antigravity' | 'codex') =>
    req<{ ok: boolean; config: WakeupConfigDTO }>(`/api/wakeup?platform=${platform}`),
  updateWakeup: (payload: {
    platform: 'antigravity' | 'codex';
    enabled?: boolean;
    intervalMinutes?: number;
    runNow?: boolean;
  }) =>
    req<{ ok: boolean; config: WakeupConfigDTO; message: string }>('/api/wakeup', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // Real local Token Usage & Antigravity Desktop Settings
  getTokenUsage: (platform: 'antigravity' | 'codex', range: string, force?: boolean) =>
    req<TokenUsageSummaryDTO>(`/api/token-usage?platform=${platform}&range=${range}${force ? '&force=1' : ''}`),
  getDesktopSettings: () => req<AntigravityDesktopSettingsDTO>('/api/ag/desktop-settings'),
  updateDesktopSettings: (patch: Partial<AntigravityDesktopSettingsDTO> & { restoreDefaults?: boolean }) =>
    req<AntigravityDesktopSettingsDTO>('/api/ag/desktop-settings', {
      method: 'POST',
      body: JSON.stringify(patch),
    }),

  // Instances, Wakeup Tasks, Groups, Codex Providers & Verification
  listInstances: (platform: 'antigravity' | 'codex') =>
    req<{ ok: boolean; items: InstanceProfileDTO[] }>(`/api/instances?platform=${platform}`),
  mutateInstance: (payload: {
    action: 'create' | 'update' | 'duplicate' | 'delete' | 'openDir';
    id?: string;
    platform: 'antigravity' | 'codex';
    name?: string;
    dataDir?: string;
    bindAccount?: string;
    extraArgs?: string;
  }) =>
    req<{ ok: boolean; items?: InstanceProfileDTO[]; message?: string }>('/api/instances', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  listWakeupTasks: (platform: 'antigravity' | 'codex') =>
    req<{ ok: boolean; items: WakeupTaskDTO[] }>(`/api/wakeup-tasks?platform=${platform}`),
  mutateWakeupTask: (payload: {
    action: 'create' | 'update' | 'toggle' | 'delete' | 'run';
    id?: string;
    platform: 'antigravity' | 'codex';
    name?: string;
    triggerMode?: 'scheduled' | 'quota_reset' | 'startup';
    intervalMinutes?: number;
    model?: string;
    prompt?: string;
    accounts?: string[];
  }) =>
    req<{ ok: boolean; items: WakeupTaskDTO[]; message?: string }>('/api/wakeup-tasks', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getWakeupHistory: (platform: 'antigravity' | 'codex') =>
    req<{ ok: boolean; items: WakeupHistoryDTO[] }>(`/api/wakeup-history?platform=${platform}`),

  listGroups: (platform: 'antigravity' | 'codex') =>
    req<{ ok: boolean; items: AccountGroupDTO[] }>(`/api/groups?platform=${platform}`),
  mutateGroup: (payload: {
    action: 'create' | 'delete';
    id?: string;
    platform: 'antigravity' | 'codex';
    name?: string;
    accounts?: string[];
  }) =>
    req<{ ok: boolean; items: AccountGroupDTO[] }>('/api/groups', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  listCodexProviders: () => req<{ ok: boolean; items: CodexProviderDTO[] }>('/api/codex/providers'),
  mutateCodexProvider: (payload: {
    action: 'create' | 'delete' | 'toggle';
    id?: string;
    name?: string;
    baseUrl?: string;
    apiKey?: string;
    wireApi?: string;
  }) =>
    req<{ ok: boolean; items: CodexProviderDTO[] }>('/api/codex/providers', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  runVerification: (platform: 'antigravity' | 'codex') =>
    req<{ ok: boolean; message: string }>('/api/verification/run', {
      method: 'POST',
      body: JSON.stringify({ platform }),
    }),

  // MCP & Logs
  listMcp: () => req<{ ok: boolean; items: McpServerDTO[] }>('/api/mcp'),
  mutateMcp: (payload: {
    action: 'save' | 'delete' | 'toggle' | 'toggle-target';
    name: string;
    transport?: 'stdio' | 'http';
    command?: string;
    args?: string[];
    url?: string;
    targets?: string[];
    target?: string;
    enabled?: boolean;
  }) =>
    req<{ ok: boolean; items?: McpServerDTO[]; message?: string }>('/api/mcp', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getLogs: (file?: string, limit = 200) =>
    req<LogSnapshotDTO>(
      `/api/logs?limit=${limit}${file ? `&file=${encodeURIComponent(file)}` : ''}`,
    ),
  openLogsDir: () => req<{ ok: boolean }>('/api/logs/open-dir', { method: 'POST' }),

  // System actions
  openFolder: (target: 'ag' | 'codex' | 'root') =>
    req<{ ok: boolean }>('/api/system/open-folder', { method: 'POST', body: JSON.stringify({ target }) }),
  openTerminal: (target: 'ag' | 'codex' | 'root', command?: string, email?: string) =>
    req<{ ok: boolean; terminal?: string; message?: string }>('/api/system/open-terminal', {
      method: 'POST',
      body: JSON.stringify({ target, command: command || '', email }),
    }),
  launchApp: (target: 'ag' | 'codex', email?: string) =>
    req<{ ok: boolean; message?: string }>('/api/system/launch-app', {
      method: 'POST',
      body: JSON.stringify({ target, email }),
    }),
  openUrl: (url: string) =>
    req<{ ok: boolean }>('/api/system/open-url', { method: 'POST', body: JSON.stringify({ url }) }),
  checkUpdate: () => req<{ ok: boolean; message: string }>('/api/system/check-update', { method: 'POST' }),
  getUpdaterStatus: () => req<UpdateStatusDTO>('/api/updater/status'),
  checkReleaseUpdate: () => req<UpdateStatusDTO>('/api/updater/check', { method: 'POST' }),
  installUpdate: () => req<{ ok: boolean; status?: string }>('/api/updater/install', { method: 'POST' }),
  syncCeoKit: () => req<{ ok: boolean; message: string }>('/api/ceokit/sync', { method: 'POST' }),
};
