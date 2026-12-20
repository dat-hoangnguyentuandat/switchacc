import { useEffect, useMemo, useState } from 'react';
import {
  PlugZap,
  Plus,
  RefreshCw,
  Search,
  Terminal,
  Globe2,
  Trash2,
  Pencil,
  X,
} from 'lucide-react';
import { api, type McpServerDTO } from '../api';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { useI18n } from '../utils/i18n';

interface McpPageProps {
  onToast: (msg: string) => void;
}

const ALL_TARGETS = ['antigravity', 'antigravity-cli', 'codex'] as const;

export function McpPage({ onToast }: McpPageProps) {
  const { tr } = useI18n();
  const [items, setItems] = useState<McpServerDTO[]>([]);
  const [loading, setLoading] = useState(false);
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [search, setSearch] = useState('');
  const [targetFilter, setTargetFilter] = useState<'ALL' | 'antigravity' | 'antigravity-cli' | 'codex'>('ALL');

  const [editorOpen, setEditorOpen] = useState(false);
  const [editName, setEditName] = useState('');
  const [editTransport, setEditTransport] = useState<'stdio' | 'http'>('stdio');
  const [editCommand, setEditCommand] = useState('');
  const [editArgs, setEditArgs] = useState('');
  const [editUrl, setEditUrl] = useState('');
  const [editTargets, setEditTargets] = useState<string[]>([...ALL_TARGETS]);
  const [deleteTarget, setDeleteTarget] = useState<string | null>(null);

  const load = async () => {
    const started = Date.now();
    setLoading(true);
    try {
      const res = await api.listMcp();
      setItems(res.items || []);
    } finally {
      window.setTimeout(() => setLoading(false), Math.max(0, 600 - (Date.now() - started)));
    }
  };

  useEffect(() => {
    void load();
  }, []);

  const enabledCount = useMemo(() => items.filter((it) => it.enabled).length, [items]);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return items.filter((it) => {
      if (targetFilter !== 'ALL' && !it.targets.includes(targetFilter)) return false;
      if (
        q &&
        !it.name.toLowerCase().includes(q) &&
        !(it.command || '').toLowerCase().includes(q) &&
        !(it.url || '').toLowerCase().includes(q)
      ) {
        return false;
      }
      return true;
    });
  }, [items, search, targetFilter]);

  const openEditor = (srv?: McpServerDTO) => {
    if (srv) {
      setEditName(srv.name);
      setEditTransport(srv.transport);
      setEditCommand(srv.command || '');
      setEditArgs((srv.args || []).join(' '));
      setEditUrl(srv.url || '');
      setEditTargets(
        srv.targets.length
          ? srv.targets
          : srv.lastTargets?.length
            ? srv.lastTargets
            : [...ALL_TARGETS],
      );
    } else {
      setEditName('');
      setEditTransport('stdio');
      setEditCommand('');
      setEditArgs('');
      setEditUrl('');
      setEditTargets([...ALL_TARGETS]);
    }
    setEditorOpen(true);
  };

  const handleToggleServer = async (srv: McpServerDTO) => {
    const key = `toggle:${srv.name}`;
    setBusyKey(key);
    try {
      const res = await api.mutateMcp({
        action: 'toggle',
        name: srv.name,
        enabled: !srv.enabled,
      });
      if (res.items) setItems(res.items);
      if (res.message) onToast(res.message);
    } catch (err) {
      onToast(
        err instanceof Error
          ? err.message
          : tr('Không thể đổi trạng thái MCP', 'Failed to toggle MCP status', '无法切换 MCP 状态'),
      );
    } finally {
      setBusyKey(null);
    }
  };

  const handleToggleTarget = async (srv: McpServerDTO, target: string) => {
    const key = `target:${srv.name}:${target}`;
    setBusyKey(key);
    try {
      const res = await api.mutateMcp({
        action: 'toggle-target',
        name: srv.name,
        target,
      });
      if (res.items) setItems(res.items);
      if (res.message) onToast(res.message);
    } catch (err) {
      onToast(
        err instanceof Error
          ? err.message
          : tr('Không thể đổi nền tảng MCP', 'Failed to toggle MCP target', '无法切换 MCP 平台'),
      );
    } finally {
      setBusyKey(null);
    }
  };

  return (
    <main className="main-content accounts-page">
      <header className="account-page-header">
        <div className="page-top-strip">
          <div className="page-top-strip-left">
            <span className="page-top-strip-label">MCP</span>
          </div>
          <div className="page-top-strip-right">
            <div className="ag-installed-version-badge">
              <PlugZap size={13} />
              <span>
                {tr(
                  `${enabledCount} / ${items.length} máy chủ MCP đang bật`,
                  `${enabledCount} / ${items.length} MCP servers enabled`,
                  `已启用 ${enabledCount} / ${items.length} 个 MCP 服务器`,
                )}
              </span>
            </div>
          </div>
        </div>

        <div className="page-tabs-row page-tabs-center page-tabs-row-with-leading">
          <div className="page-tabs-leading">
            <div className="platform-group-switcher-trigger">
              <PlugZap size={15} />
              <span className="platform-group-switcher-trigger-label">MCP</span>
            </div>
          </div>
          <div className="page-tabs filter-tabs">
            <button type="button" className="filter-tab active">
              <PlugZap className="tab-icon" size={14} />
              <span>{tr('Máy chủ MCP', 'MCP Servers', 'MCP 服务器')}</span>
            </button>
          </div>
        </div>
      </header>

      <div className="toolbar account-overview-toolbar">
        <div className="toolbar-left">
          <div className="search-box">
            <Search size={15} className="search-icon" />
            <input
              type="text"
              placeholder={tr('Tìm kiếm máy chủ MCP...', 'Search MCP servers...', '搜索 MCP 服务器...')}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>

          <select
            className="switchacc-toolbar-select"
            value={targetFilter}
            onChange={(e) => setTargetFilter(e.target.value as any)}
          >
            <option value="ALL">
              {tr(
                `Tất cả nền tảng (${items.length})`,
                `All targets (${items.length})`,
                `全部平台 (${items.length})`,
              )}
            </option>
            <option value="antigravity">Antigravity Desktop</option>
            <option value="antigravity-cli">Antigravity CLI</option>
            <option value="codex">Codex (config.toml)</option>
          </select>
        </div>

        <div className="toolbar-right">
          <button type="button" className="btn btn-primary btn-sm" onClick={() => openEditor()}>
            <Plus size={14} />
            <span>{tr('Thêm MCP', 'Add MCP', '添加 MCP')}</span>
          </button>
          <button
            type="button"
            className="btn btn-secondary icon-only"
            onClick={() => void load()}
            disabled={loading}
            title={tr('Làm mới danh sách MCP', 'Refresh MCP list', '刷新 MCP 列表')}
          >
            <RefreshCw size={14} className={loading ? 'loading-spinner' : ''} />
          </button>
        </div>
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 10, paddingTop: 10, paddingBottom: 24 }}>
        {filtered.length === 0 ? (
          <div className="settings-group" style={{ padding: 36, textAlign: 'center', color: 'var(--text-muted)', fontSize: 13 }}>
            {tr(
              'Không tìm thấy máy chủ MCP nào phù hợp. Nhấn ',
              'No matching MCP servers found. Click ',
              '未找到匹配的 MCP 服务器。点击 ',
            )}
            <strong>+ {tr('Thêm MCP', 'Add MCP', '添加 MCP')}</strong>
            {tr(' để cấu hình.', ' to configure one.', ' 进行配置。')}
          </div>
        ) : (
          filtered.map((srv) => {
            const isToggling = busyKey?.startsWith(`toggle:${srv.name}`) || busyKey?.startsWith(`target:${srv.name}:`);
            return (
              <div
                key={srv.name}
                className="settings-group"
                style={{ padding: 16, opacity: srv.enabled ? 1 : 0.72, transition: 'opacity 0.15s ease' }}
              >
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                    {srv.transport === 'http' ? <Globe2 size={15} /> : <Terminal size={15} />}
                    <strong style={{ fontSize: 14.5 }}>{srv.name}</strong>
                    <span className="switchacc-gw-chip">{srv.transport.toUpperCase()}</span>
                    {ALL_TARGETS.map((tg) => {
                      const active = srv.targets.includes(tg);
                      return (
                        <button
                          key={tg}
                          type="button"
                          disabled={Boolean(isToggling)}
                          onClick={() => void handleToggleTarget(srv, tg)}
                          className={active ? 'current-tag' : 'switchacc-gw-chip'}
                          title={
                            active
                              ? tr(
                                  `Tắt ${srv.name} trên ${tg}`,
                                  `Disable ${srv.name} on ${tg}`,
                                  `在 ${tg} 上禁用 ${srv.name}`,
                                )
                              : tr(
                                  `Bật ${srv.name} trên ${tg}`,
                                  `Enable ${srv.name} on ${tg}`,
                                  `在 ${tg} 上启用 ${srv.name}`,
                                )
                          }
                          style={{
                            cursor: 'pointer',
                            opacity: active ? 1 : 0.48,
                            border: active ? undefined : '1px dashed var(--border)',
                            transition: 'opacity 0.15s ease',
                          }}
                        >
                          {tg}
                        </button>
                      );
                    })}
                  </div>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                    <label
                      className="switch"
                      title={
                        srv.enabled
                          ? tr(`Tắt MCP ${srv.name}`, `Disable MCP ${srv.name}`, `禁用 MCP ${srv.name}`)
                          : tr(`Bật MCP ${srv.name}`, `Enable MCP ${srv.name}`, `启用 MCP ${srv.name}`)
                      }
                      style={{ marginRight: 2 }}
                    >
                      <input
                        type="checkbox"
                        checked={srv.enabled}
                        disabled={Boolean(isToggling)}
                        onChange={() => void handleToggleServer(srv)}
                      />
                      <span className="slider" />
                    </label>
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      onClick={() => openEditor(srv)}
                      title={tr('Chỉnh sửa', 'Edit', '编辑')}
                    >
                      <Pencil size={13} />
                    </button>
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      title={tr('Xóa máy chủ MCP', 'Delete MCP server', '删除 MCP 服务器')}
                      onClick={() => setDeleteTarget(srv.name)}
                    >
                      <Trash2 size={13} />
                    </button>
                  </div>
                </div>
              </div>
            );
          })
        )}
      </div>

      {deleteTarget && (
        <ConfirmDialog
          title={tr('Xóa máy chủ MCP', 'Delete MCP Server', '删除 MCP 服务器')}
          message={tr(
            `Bạn có chắc muốn xóa hoàn toàn máy chủ MCP "${deleteTarget}" khỏi các file cấu hình?`,
            `Are you sure you want to permanently remove MCP server "${deleteTarget}" from all config files?`,
            `确定要从所有配置文件中永久删除 MCP 服务器 "${deleteTarget}" 吗？`,
          )}
          confirmLabel={tr('Xóa MCP', 'Delete MCP', '删除 MCP')}
          onConfirm={async () => {
            const name = deleteTarget;
            const res = await api.mutateMcp({ action: 'delete', name });
            if (res.items) setItems(res.items);
            setDeleteTarget(null);
            onToast(res.message || tr(`Đã xóa ${name}`, `Deleted ${name}`, `已删除 ${name}`));
          }}
          onCancel={() => setDeleteTarget(null)}
        />
      )}

      {editorOpen && (
        <div className="switchacc-modal-backdrop" onClick={() => setEditorOpen(false)}>
          <div className="switchacc-modal" style={{ width: 'min(560px, 100%)' }} onClick={(e) => e.stopPropagation()}>
            <div className="switchacc-modal-header">
              <h3>{tr('Cấu hình Máy chủ MCP', 'Configure MCP Server', '配置 MCP 服务器')}</h3>
              <button type="button" className="btn btn-secondary icon-only" onClick={() => setEditorOpen(false)}>
                <X size={15} />
              </button>
            </div>
            <div className="switchacc-modal-body">
              <input
                className="switchacc-input"
                placeholder={tr(
                  'Tên máy chủ MCP (ví dụ: context7, github, rea)',
                  'MCP server name (e.g., context7, github, rea)',
                  'MCP 服务器名称（例如：context7、github、rea）',
                )}
                value={editName}
                onChange={(e) => setEditName(e.target.value)}
              />
              <select
                className="switchacc-input"
                value={editTransport}
                onChange={(e) => setEditTransport(e.target.value as 'stdio' | 'http')}
              >
                <option value="stdio">
                  {tr('STDIO (Lệnh thực thi cục bộ)', 'STDIO (Local command)', 'STDIO（本地命令）')}
                </option>
                <option value="http">
                  {tr('HTTP / SSE (Endpoint từ xa)', 'HTTP / SSE (Remote endpoint)', 'HTTP / SSE（远程端点）')}
                </option>
              </select>
              {editTransport === 'stdio' ? (
                <>
                  <input
                    className="switchacc-input"
                    placeholder={tr(
                      'Command (ví dụ: npx, python, node)',
                      'Command (e.g., npx, python, node)',
                      '命令（例如：npx、python、node）',
                    )}
                    value={editCommand}
                    onChange={(e) => setEditCommand(e.target.value)}
                  />
                  <input
                    className="switchacc-input"
                    placeholder={tr(
                      'Tham số cách nhau bằng khoảng trắng (ví dụ: -y @upstash/context7-mcp)',
                      'Space-separated arguments (e.g., -y @upstash/context7-mcp)',
                      '以空格分隔的参数（例如：-y @upstash/context7-mcp）',
                    )}
                    value={editArgs}
                    onChange={(e) => setEditArgs(e.target.value)}
                  />
                </>
              ) : (
                <input
                  className="switchacc-input"
                  placeholder={tr(
                    'Server URL (ví dụ: http://127.0.0.1:8080/mcp)',
                    'Server URL (e.g., http://127.0.0.1:8080/mcp)',
                    '服务器 URL（例如：http://127.0.0.1:8080/mcp）',
                  )}
                  value={editUrl}
                  onChange={(e) => setEditUrl(e.target.value)}
                />
              )}
              <div style={{ display: 'flex', gap: 14, flexWrap: 'wrap', fontSize: 12.5, color: 'var(--text-secondary)' }}>
                {ALL_TARGETS.map((tg) => (
                  <label key={tg} style={{ display: 'inline-flex', alignItems: 'center', gap: 6, cursor: 'pointer' }}>
                    <input
                      type="checkbox"
                      checked={editTargets.includes(tg)}
                      onChange={() =>
                        setEditTargets((prev) =>
                          prev.includes(tg) ? prev.filter((x) => x !== tg) : [...prev, tg],
                        )
                      }
                    />
                    <span>{tg}</span>
                  </label>
                ))}
              </div>
            </div>
            <div className="switchacc-modal-footer">
              <button type="button" className="btn btn-secondary" onClick={() => setEditorOpen(false)}>
                {tr('Hủy', 'Cancel', '取消')}
              </button>
              <button
                type="button"
                className="btn btn-primary"
                onClick={async () => {
                  if (!editName.trim()) {
                    onToast(
                      tr(
                        'Vui lòng nhập tên MCP server',
                        'Please enter an MCP server name',
                        '请输入 MCP 服务器名称',
                      ),
                    );
                    return;
                  }
                  const res = await api.mutateMcp({
                    action: 'save',
                    name: editName.trim(),
                    transport: editTransport,
                    command: editCommand.trim(),
                    args: editArgs.trim() ? editArgs.trim().split(/\s+/) : [],
                    url: editUrl.trim(),
                    targets: editTargets,
                  });
                  if (res.items) setItems(res.items);
                  setEditorOpen(false);
                  onToast(res.message || tr('Đã lưu MCP server', 'Saved MCP server', '已保存 MCP 服务器'));
                }}
              >
                {tr('Lưu cấu hình', 'Save Config', '保存配置')}
              </button>
            </div>
          </div>
        </div>
      )}
    </main>
  );
}
