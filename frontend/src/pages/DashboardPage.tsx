import { useState } from 'react';
import { Users, Sparkles, RotateCw, ArrowRight } from 'lucide-react';
import { RobotIcon } from '../icons/RobotIcon';
import { CodexIcon } from '../icons/CodexIcon';
import type { AppStateDTO } from '../api';
import type { NavPage } from '../components/SideNav';
import { useI18n } from '../utils/i18n';

interface DashboardPageProps {
  state: AppStateDTO;
  onNavigate: (p: NavPage) => void;
  onRefreshAG: () => Promise<void>;
  onRefreshCodex: () => Promise<void>;
}

function maskEmail(email: string, masked: boolean): string {
  if (!masked || !email.includes('@')) return email;
  const [user, domain] = email.split('@');
  const u = user.length <= 2 ? user[0] + '*' : user.slice(0, 2) + '***' + user.slice(-1);
  const dot = domain.lastIndexOf('.');
  const d = dot > 1 ? domain[0] + '***' + domain[dot - 1] + domain.slice(dot) : domain;
  return `${u}@${d}`;
}

export function DashboardPage({
  state,
  onNavigate,
  onRefreshAG,
  onRefreshCodex,
}: DashboardPageProps) {
  const { tr } = useI18n();
  const [spinAG, setSpinAG] = useState(false);
  const [spinCX, setSpinCX] = useState(false);
  const agCurrent = state.antigravity.find((a) => a.isCurrent) || state.antigravity[0];
  const cxCurrent = state.codex.find((a) => a.isCurrent) || state.codex[0];
  const totalAccounts = state.antigravity.length + state.codex.length;
  const mask = state.preferences.maskEmails;

  return (
    <main className="main-content dashboard-page">
      <div className="page-header" style={{ marginBottom: 18 }}>
        <div className="page-title">{tr('Bảng điều khiển', 'Dashboard', '仪表盘')}</div>
        <div className="page-subtitle">
          {tr(
            `Tổng quan nhanh tài khoản Antigravity và Codex của switchacc v${state.version}`,
            `Quick overview of Antigravity and Codex accounts in switchacc v${state.version}`,
            `switchacc v${state.version} 中 Antigravity 与 Codex 账号快速概览`,
          )}
        </div>
      </div>

      <div className="stats-row" style={{ marginBottom: 20, gridTemplateColumns: 'repeat(3, minmax(0, 1fr))' }}>
        <div className="stat-card">
          <div className="stat-icon">
            <Users size={20} />
          </div>
          <div className="stat-info">
            <div className="stat-value">{totalAccounts}</div>
            <div className="stat-label">{tr('Tổng số tài khoản', 'Total Accounts', '账号总数')}</div>
          </div>
        </div>

        <div className="stat-card">
          <div className="stat-icon">
            <RobotIcon size={20} />
          </div>
          <div className="stat-info">
            <div className="stat-value">{state.antigravity.length}</div>
            <div className="stat-label">
              {tr('Tài khoản Antigravity', 'Antigravity Accounts', 'Antigravity 账号')}
            </div>
          </div>
        </div>

        <div className="stat-card">
          <div className="stat-icon">
            <CodexIcon size={20} />
          </div>
          <div className="stat-info">
            <div className="stat-value">{state.codex.length}</div>
            <div className="stat-label">
              {tr('Tài khoản Codex', 'Codex Accounts', 'Codex 账号')}
            </div>
          </div>
        </div>
      </div>

      <div className="cards-split-row">
        {/* Antigravity summary card */}
        <section className="main-card">
          <div className="main-card-header">
            <div className="main-card-title switchacc-card-title-row">
              <RobotIcon size={20} />
              <span>Antigravity</span>
              <span className="tier-badge pro" style={{ marginLeft: 6 }}>
                {tr(
                  `${state.antigravity.length} tài khoản`,
                  `${state.antigravity.length} accounts`,
                  `${state.antigravity.length} 个账号`,
                )}
              </span>
            </div>
            <div style={{ display: 'flex', gap: 6 }}>
              <button
                type="button"
                className="btn btn-secondary btn-sm icon-only"
                disabled={spinAG}
                onClick={async () => {
                  const s = Date.now();
                  setSpinAG(true);
                  try {
                    await onRefreshAG();
                  } finally {
                    window.setTimeout(() => setSpinAG(false), Math.max(0, 650 - (Date.now() - s)));
                  }
                }}
                title={tr('Làm mới Antigravity', 'Refresh Antigravity', '刷新 Antigravity')}
              >
                <RotateCw size={14} className={spinAG ? 'loading-spinner' : ''} />
              </button>
              <button
                type="button"
                className="btn btn-primary btn-sm"
                onClick={() => onNavigate('antigravity')}
              >
                <span>{tr('Quản lý', 'Manage', '管理')}</span>
                <ArrowRight size={14} />
              </button>
            </div>
          </div>

          <div className="switchacc-dash-card-body">
            {agCurrent ? (
              <div className="switchacc-dash-account">
                <div className="card-top">
                  <span className="account-email">{maskEmail(agCurrent.email, mask)}</span>
                  {agCurrent.isCurrent && (
                    <span className="current-tag">{tr('Hiện tại', 'Active', '当前')}</span>
                  )}
                  <span className="tier-badge free">{(agCurrent.tier || 'FREE').toUpperCase()}</span>
                </div>
                <div className="card-quota-grid antigravity-card-quota" style={{ marginTop: 12 }}>
                  <div className="ag-quota-grid">
                    <div className="ag-quota-family">
                      <span className="ag-quota-family-name" data-family="Gemini">
                        Gemini
                      </span>
                      <div className="ag-quota-cell high">
                        <span className="ag-quota-cell-label">5h</span>
                        <div className="ag-quota-cell-meter">
                          <div className="ag-quota-bar-track">
                            {agCurrent.gemini5h.percentage != null && (
                              <div
                                className="ag-quota-bar-fill high"
                                style={{ width: `${agCurrent.gemini5h.percentage}%` }}
                              />
                            )}
                          </div>
                          <span className="ag-quota-cell-pct high">
                            {agCurrent.gemini5h.percentage == null
                              ? '-'
                              : `${Math.round(agCurrent.gemini5h.percentage)}%`}
                          </span>
                        </div>
                      </div>
                      <div className="ag-quota-cell high">
                        <span className="ag-quota-cell-label">{tr('Tuần', 'Weekly', '每周')}</span>
                        <div className="ag-quota-cell-meter">
                          <div className="ag-quota-bar-track">
                            {agCurrent.geminiWeekly.percentage != null && (
                              <div
                                className="ag-quota-bar-fill high"
                                style={{ width: `${agCurrent.geminiWeekly.percentage}%` }}
                              />
                            )}
                          </div>
                          <span className="ag-quota-cell-pct high">
                            {agCurrent.geminiWeekly.percentage == null
                              ? '-'
                              : `${Math.round(agCurrent.geminiWeekly.percentage)}%`}
                          </span>
                        </div>
                      </div>
                    </div>
                  </div>
                </div>
              </div>
            ) : (
              <div style={{ padding: '24px 0', color: 'var(--text-secondary)', fontSize: 13 }}>
                {tr(
                  'Chưa có tài khoản Antigravity nào.',
                  'No Antigravity accounts yet.',
                  '暂无 Antigravity 账号。',
                )}
              </div>
            )}
          </div>
        </section>

        {/* Codex summary card */}
        <section className="main-card">
          <div className="main-card-header">
            <div className="main-card-title switchacc-card-title-row">
              <CodexIcon size={20} />
              <span>Codex</span>
              <span className="tier-badge plus" style={{ marginLeft: 6 }}>
                {tr(
                  `${state.codex.length} tài khoản`,
                  `${state.codex.length} accounts`,
                  `${state.codex.length} 个账号`,
                )}
              </span>
            </div>
            <div style={{ display: 'flex', gap: 6 }}>
              <button
                type="button"
                className="btn btn-secondary btn-sm icon-only"
                disabled={spinCX}
                onClick={async () => {
                  const s = Date.now();
                  setSpinCX(true);
                  try {
                    await onRefreshCodex();
                  } finally {
                    window.setTimeout(() => setSpinCX(false), Math.max(0, 650 - (Date.now() - s)));
                  }
                }}
                title={tr('Làm mới Codex', 'Refresh Codex', '刷新 Codex')}
              >
                <RotateCw size={14} className={spinCX ? 'loading-spinner' : ''} />
              </button>
              <button
                type="button"
                className="btn btn-primary btn-sm"
                onClick={() => onNavigate('codex')}
              >
                <span>{tr('Quản lý', 'Manage', '管理')}</span>
                <ArrowRight size={14} />
              </button>
            </div>
          </div>

          <div className="switchacc-dash-card-body">
            {cxCurrent ? (
              <div className="switchacc-dash-account">
                <div className="card-top">
                  <span className="account-email">{maskEmail(cxCurrent.email, mask)}</span>
                  {cxCurrent.isCurrent && (
                    <span className="current-tag">{tr('Hiện tại', 'Active', '当前')}</span>
                  )}
                  <span className="tier-badge plus">{(cxCurrent.plan || 'FREE').toUpperCase()}</span>
                </div>
                <div className="card-quota-grid antigravity-card-quota" style={{ marginTop: 12 }}>
                  <div className="ag-quota-grid">
                    <div className="ag-quota-family" style={{ gridTemplateColumns: '1fr 1fr' }}>
                      <div className="ag-quota-cell high">
                        <span className="ag-quota-cell-label">5h</span>
                        <div className="ag-quota-cell-meter">
                          <div className="ag-quota-bar-track">
                            {cxCurrent.quota5h.percentage != null && (
                              <div
                                className="ag-quota-bar-fill high"
                                style={{ width: `${cxCurrent.quota5h.percentage}%` }}
                              />
                            )}
                          </div>
                          <span className="ag-quota-cell-pct high">
                            {cxCurrent.quota5h.percentage == null
                              ? '-'
                              : `${Math.round(cxCurrent.quota5h.percentage)}%`}
                          </span>
                        </div>
                      </div>
                      <div className="ag-quota-cell high">
                        <span className="ag-quota-cell-label">{tr('Tuần', 'Weekly', '每周')}</span>
                        <div className="ag-quota-cell-meter">
                          <div className="ag-quota-bar-track">
                            {cxCurrent.quotaWeekly.percentage != null && (
                              <div
                                className="ag-quota-bar-fill high"
                                style={{ width: `${cxCurrent.quotaWeekly.percentage}%` }}
                              />
                            )}
                          </div>
                          <span className="ag-quota-cell-pct high">
                            {cxCurrent.quotaWeekly.percentage == null
                              ? '-'
                              : `${Math.round(cxCurrent.quotaWeekly.percentage)}%`}
                          </span>
                        </div>
                      </div>
                    </div>
                  </div>
                </div>
              </div>
            ) : (
              <div style={{ padding: '24px 0', color: 'var(--text-secondary)', fontSize: 13 }}>
                <Sparkles size={15} style={{ display: 'inline', verticalAlign: '-2px', marginRight: 6 }} />
                {tr(
                  'Chưa có tài khoản Codex nào. Mở tab Codex để đăng nhập OAuth hoặc nhập auth.json.',
                  'No Codex accounts yet. Open the Codex tab to sign in with OAuth or import auth.json.',
                  '暂无 Codex 账号。请打开 Codex 标签页通过 OAuth 登录或导入 auth.json。',
                )}
              </div>
            )}
          </div>
        </section>
      </div>
    </main>
  );
}
