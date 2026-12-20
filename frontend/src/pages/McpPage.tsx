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

interface McpPageProps {
  onToast: (msg: string) => void;
}

const ALL_TARGETS = ['antigravity', 'antigravity-cli', 'codex'] as const;

export function McpPage({ onToast }: McpPageProps) {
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
      onToast(err instanceof Error ? err.message : 'Không thể đổi trạng thái MCP');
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
      onToast(err instanceof Error ? err.message : 'Không thể đổi nền tảng MCP');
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
                {enabledCount} / {items.length} máy chủ MCP đang bật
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
              <span>Máy chủ MCP</span>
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
              placeholder="Tìm kiếm máy chủ MCP..."
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>

          <select
            className="switchacc-toolbar-select"
            value={targetFilter}
            onChange={(e) => setTargetFilter(e.target.value as any)}
          >
            <option value="ALL">Tất cả nền tảng ({items.length})</option>
            <option value="antigravity">Antigravity Desktop</option>
            <option value="antigravity-cli">Antigravity CLI</option>
            <option value="codex">Codex (config.toml)</option>
          </select>
        </div>

        <div className="toolbar-right">
          <button type="button" className="btn btn-primary btn-sm" onClick={() => openEditor()}>
            <Plus size={14} />
            <span>Thêm MCP</span>
          </button>
          <button
            type="button"
            className="btn btn-secondary icon-only"
            onClick={() => void load()}
            disabled={loading}
            title="Làm mới danh sách MCP"
          >
            <RefreshCw size={14} className={loading ? 'loading-spinner' : ''} />
          </button>
        </div>
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 10, paddingTop: 10, paddingBottom: 24 }}>
        {filtered.length === 0 ? (
          <div className="settings-group" style={{ padding: 36, textAlign: 'center', color: 'var(--text-muted)', fontSize: 13 }}>
            Không tìm thấy máy chủ MCP nào phù hợp. Nhấn <strong>+ Thêm MCP</strong> để cấu hình.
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
                          title={active ? `Tắt ${srv.name} trên ${tg}` : `Bật ${srv.name} trên ${tg}`}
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
                      title={srv.enabled ? `Tắt MCP ${srv.name}` : `Bật MCP ${srv.name}`}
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
                    <button type="button" className="btn btn-secondary btn-sm" onClick={() => openEditor(srv)} title="Chỉnh sửa">
                      <Pencil size={13} />
                    </button>
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      title="Xóa máy chủ MCP"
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
          title="Xóa máy chủ MCP"
          message={`Bạn có chắc muốn xóa hoàn toàn máy chủ MCP "${deleteTarget}" khỏi các file cấu hình?`}
          confirmLabel="Xóa MCP"
          onConfirm={async () => {
            const name = deleteTarget;
            const res = await api.mutateMcp({ action: 'delete', name });
            if (res.items) setItems(res.items);
            setDeleteTarget(null);
            onToast(res.message || `Đã xóa ${name}`);
          }}
          onCancel={() => setDeleteTarget(null)}
        />
      )}

      {editorOpen && (
        <div className="switchacc-modal-backdrop" onClick={() => setEditorOpen(false)}>
          <div className="switchacc-modal" style={{ width: 'min(560px, 100%)' }} onClick={(e) => e.stopPropagation()}>
            <div className="switchacc-modal-header">
              <h3>Cấu hình Máy chủ MCP</h3>
              <button type="button" className="btn btn-secondary icon-only" onClick={() => setEditorOpen(false)}>
                <X size={15} />
              </button>
            </div>
            <div className="switchacc-modal-body">
              <input
                className="switchacc-input"
                placeholder="Tên máy chủ MCP (ví dụ: context7, github, rea)"
                value={editName}
                onChange={(e) => setEditName(e.target.value)}
              />
              <select
                className="switchacc-input"
                value={editTransport}
                onChange={(e) => setEditTransport(e.target.value as 'stdio' | 'http')}
              >
                <option value="stdio">STDIO (Lệnh thực thi cục bộ)</option>
                <option value="http">HTTP / SSE (Endpoint từ xa)</option>
              </select>
              {editTransport === 'stdio' ? (
                <>
                  <input
                    className="switchacc-input"
                    placeholder="Command (ví dụ: npx, python, node)"
                    value={editCommand}
                    onChange={(e) => setEditCommand(e.target.value)}
                  />
                  <input
                    className="switchacc-input"
                    placeholder="Tham số cách nhau bằng khoảng trắng (ví dụ: -y @upstash/context7-mcp)"
                    value={editArgs}
                    onChange={(e) => setEditArgs(e.target.value)}
                  />
                </>
              ) : (
                <input
                  className="switchacc-input"
                  placeholder="Server URL (ví dụ: http://127.0.0.1:8080/mcp)"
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
                Hủy
              </button>
              <button
                type="button"
                className="btn btn-primary"
                onClick={async () => {
                  if (!editName.trim()) {
                    onToast('Vui lòng nhập tên MCP server');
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
                  onToast(res.message || 'Đã lưu MCP server');
                }}
              >
                Lưu cấu hình
              </button>
            </div>
          </div>
        </div>
      )}
    </main>
  );
}
