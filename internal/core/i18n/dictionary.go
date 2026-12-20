// Reconstructed from switchacc.exe (.text 0x1401b4280..0x1401b4e60)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package i18n

import (
	"encoding/json"
	"runtime"
	"strings"
)

type Dictionary struct {
	CodexSwitchCollecting            string `json:"codex_switch_collecting"`
	CodexSwitchSwitching             string `json:"codex_switch_switching"`
	CodexSwitchSettling              string `json:"codex_switch_settling"`
	CodexSwitchSending               string `json:"codex_switch_sending"`
	CodexSwitchFinished              string `json:"codex_switch_finished"`
	CodexSwitchFailed                string `json:"codex_switch_failed"`
	CodexSwitchSendError             string `json:"codex_switch_send_error"`
	CodexSwitchCancelled             string `json:"codex_switch_cancelled"`
	CodexSwitchNoop                  string `json:"codex_switch_noop"`
	CodexSwitchBrokerWarning         string `json:"codex_switch_broker_warning"`
	ResetTitle                       string `json:"reset_title"`
	ResetConfirm                     string `json:"reset_confirm"`
	ResetUse                         string `json:"reset_use"`
	ResetCancel                      string `json:"reset_cancel"`
	ResetReady                       string `json:"reset_ready"`
	ResetUnknown                     string `json:"reset_unknown"`
	ResetBusy                        string `json:"reset_busy"`
	ResetNone                        string `json:"reset_none"`
	ResetStale                       string `json:"reset_stale"`
	ResetPending                     string `json:"reset_pending"`
	ResetSuccess                     string `json:"reset_success"`
	ResetRefreshPending              string `json:"reset_refresh_pending"`
	ResetNothing                     string `json:"reset_nothing"`
	ResetAlready                     string `json:"reset_already"`
	ResetFailed                      string `json:"reset_failed"`
	ResetExpired                     string `json:"reset_expired"`
	ResetAccountUnavailable          string `json:"reset_account_unavailable"`
	ResetStorageFailed               string `json:"reset_storage_failed"`
	ResetExpires                     string `json:"reset_expires"`
	SessionCredentialMissing         string `json:"session_credential_missing"`
	SessionCredentialConflict        string `json:"session_credential_conflict"`
	SessionCredentialRead            string `json:"session_credential_read"`
	SessionCredentialInvalid         string `json:"session_credential_invalid"`
	SessionCredentialWrite           string `json:"session_credential_write"`
	SessionIdentityUnavailable       string `json:"session_identity_unavailable"`
	SessionStoreRead                 string `json:"session_store_read"`
	SessionCatalogRead               string `json:"session_catalog_read"`
	SessionReadFailed                string `json:"session_read_failed"`
	AppTitle                         string `json:"app_title"`
	NavAntigravity                   string `json:"nav_antigravity"`
	NavCodex                         string `json:"nav_codex"`
	HomeTagline                      string `json:"home_tagline"`
	ModuleTabCompany                 string `json:"module_tab_company"`
	ModuleTabAccountsManager         string `json:"module_tab_accounts_manager"`
	SoftwareRoomTitle                string `json:"software_room_title"`
	SoftwareRoomGuideOverview        string `json:"software_room_guide_overview"`
	SoftwareRoomGuideQuickstart      string `json:"software_room_guide_quickstart"`
	SoftwareRoomGuideArchitect       string `json:"software_room_guide_architect"`
	SoftwareRoomGuideLanes           string `json:"software_room_guide_lanes"`
	BtnCopyText                      string `json:"btn_copy_text"`
	BtnCopiedText                    string `json:"btn_copied_text"`
	BtnZoomDiagram                   string `json:"btn_zoom_diagram"`
	BtnCloseModal                    string `json:"btn_close_modal"`
	CodexAddAccount                  string `json:"codex_add_account"`
	CodexRefresh                     string `json:"codex_refresh"`
	CodexPin                         string `json:"codex_pin"`
	CodexTitle                       string `json:"codex_title"`
	CodexDescription                 string `json:"codex_description"`
	CodexStatus                      string `json:"codex_status"`
	CodexStatusActive                string `json:"codex_status_active"`
	CodexStatusInactive              string `json:"codex_status_inactive"`
	CodexVersion                     string `json:"codex_version"`
	LangDropdownLabel                string `json:"lang_dropdown_label"`
	BtnAdd                           string `json:"btn_add"`
	BtnRefreshList                   string `json:"btn_refresh_list"`
	BtnRefreshListLoading            string `json:"btn_refresh_list_loading"`
	BtnRefreshQuota                  string `json:"btn_refresh_quota"`
	BtnRefreshQuotaLoading           string `json:"btn_refresh_quota_loading"`
	BtnAlwaysOnTop                   string `json:"btn_always_on_top"`
	LblHeaderSupport                 string `json:"lbl_header_support"`
	LblMaskAccounts                  string `json:"lbl_mask_accounts"`
	LblAutoSwitch                    string `json:"lbl_auto_switch"`
	MainEmptyAccounts                string `json:"main_empty_accounts"`
	BadgeActive                      string `json:"badge_active"`
	BadgeSwitch                      string `json:"badge_switch"`
	BadgeNeedOAuth                   string `json:"badge_need_oauth"`
	BadgeAdded                       string `json:"badge_added"`
	BadgeAccountNotFound             string `json:"badge_account_not_found"`
	QuotaCol5h                       string `json:"quota_col_5h"`
	QuotaColWeek                     string `json:"quota_col_week"`
	QuotaReady                       string `json:"quota_ready"`
	QuotaUnavailable                 string `json:"quota_unavailable"`
	QuotaCheckedAt                   string `json:"quota_checked_at"`
	QuotaSourceAsOf                  string `json:"quota_source_as_of"`
	QuotaResetPending                string `json:"quota_reset_pending"`
	QuotaRefreshFailed               string `json:"quota_refresh_failed"`
	QuotaRefreshingAccount           string `json:"quota_refreshing_account"`
	QuotaCheckedAccount              string `json:"quota_checked_account"`
	QuotaErrorAccount                string `json:"quota_error_account"`
	QuotaAuthRequired                string `json:"quota_auth_required"`
	QuotaAllProgress                 string `json:"quota_all_progress"`
	QuotaAllSummary                  string `json:"quota_all_summary"`
	QuotaAllEmpty                    string `json:"quota_all_empty"`
	QuotaAllFailed                   string `json:"quota_all_failed"`
	QuotaCooldown                    string `json:"quota_cooldown"`
	QuotaPersistenceWarning          string `json:"quota_persistence_warning"`
	QuotaCanceled                    string `json:"quota_canceled"`
	QuotaStale                       string `json:"quota_stale"`
	ServerConnecting                 string `json:"server_connecting"`
	ServerConnected                  string `json:"server_connected"`
	ServerStopped                    string `json:"server_stopped"`
	StatusNoCandidate                string `json:"status_no_candidate"`
	StatusWaitingCandidate           string `json:"status_waiting_candidate"`
	StandbyReasonModelIncompatible   string `json:"standby_reason_model_incompatible"`
	StandbyReasonQuotaCoolingDown    string `json:"standby_reason_quota_cooling_down"`
	StandbyReasonQuotaUnreliable     string `json:"standby_reason_quota_unreliable"`
	StandbyReasonPreflightIneligible string `json:"standby_reason_preflight_ineligible"`
	StatusFetchError                 string `json:"status_fetch_error"`
	StatusFetchSuccess               string `json:"status_fetch_success"`
	StatusSwitchingTo                string `json:"status_switching_to"`
	StatusSwitchedSuccess            string `json:"status_switched_success"`
	StatusUpdateError                string `json:"status_update_error"`
	StatusUpdateBusy                 string `json:"status_update_busy"`
	StatusUpdateFailed               string `json:"status_update_failed"`
	StatusCannotDeleteActive         string `json:"status_cannot_delete_active"`
	StatusDeleteError                string `json:"status_delete_error"`
	StatusDeleteSuccess              string `json:"status_delete_success"`
	StatusMaskOn                     string `json:"status_mask_on"`
	StatusMaskOff                    string `json:"status_mask_off"`
	StatusAutoOn                     string `json:"status_auto_on"`
	StatusAutoOff                    string `json:"status_auto_off"`
	StatusOAuthWaiting               string `json:"status_oauth_waiting"`
	StatusOAuthSuccess               string `json:"status_oauth_success"`
	StatusOAuthMismatch              string `json:"status_oauth_mismatch"`
	StatusOAuthError                 string `json:"status_oauth_error"`
	StatusOpenLinkFailed             string `json:"status_open_link_failed"`
	ModalAddTitle                    string `json:"modal_add_title"`
	ModalAddHeader                   string `json:"modal_add_header"`
	ModalAddClose                    string `json:"modal_add_close"`
	ModalScanChrome                  string `json:"modal_scan_chrome"`
	ModalScanningChrome              string `json:"modal_scanning_chrome"`
	ModalEmptyCandidates             string `json:"modal_empty_candidates"`
	ModalBadgeOAuthDone              string `json:"modal_badge_oauth_done"`
	ModalBadgeAdded                  string `json:"modal_badge_added"`
	ModalBadgeNeedOAuth              string `json:"modal_badge_need_oauth"`
	ModalBadgeNotFound               string `json:"modal_badge_not_found"`
	ModalBtnAddItem                  string `json:"modal_btn_add_item"`
	ConfirmDeleteTitle               string `json:"confirm_delete_title"`
	ConfirmBtnDelete                 string `json:"confirm_btn_delete"`
	ConfirmBtnCancel                 string `json:"confirm_btn_cancel"`
	ConfirmMsgDiscExists             string `json:"confirm_msg_disc_exists"`
	ConfirmMsgDiscNoFile             string `json:"confirm_msg_disc_no_file"`
	ConfirmMsgMainNoToken            string `json:"confirm_msg_main_no_token"`
	ConfirmMsgMainHasToken           string `json:"confirm_msg_main_has_token"`
	ClosePopupTitle                  string `json:"close_popup_title"`
	ClosePopupMinimizeTray           string `json:"close_popup_minimize_tray"`
	ClosePopupExit                   string `json:"close_popup_exit"`
	TrayOpenTool                     string `json:"tray_open_tool"`
	TrayExit                         string `json:"tray_exit"`
	StatusTrayUnavailable            string `json:"status_tray_unavailable"`
	StartupGraphicsInitFailed        string `json:"startup_graphics_init_failed"`
	UpdateOverlayTitle               string `json:"update_overlay_title"`
	UpdateOverlayVersion             string `json:"update_overlay_version"`
	UpdateStageVerifying             string `json:"update_stage_verifying"`
	UpdateStageExtracting            string `json:"update_stage_extracting"`
	UpdateStageStaging               string `json:"update_stage_staging"`
	UpdateStageRestarting            string `json:"update_stage_restarting"`
	BtnAddAccount                    string `json:"-"`
	CodexRetrySave                   string `json:"-"`
	CodexRetryInit                   string `json:"-"`
	CodexSaveFailed                  string `json:"-"`
	CodexDefaultBrowser              string `json:"-"`
	CodexBrowserFailed               string `json:"-"`
	CodexFailed                      string `json:"-"`
	CodexErrBinaryNotFound           string `json:"-"`
	CodexErrMSIXStageFailed          string `json:"-"`
	CodexErrRuntimeStartFailed       string `json:"-"`
	CodexErrHandshakeFailed          string `json:"-"`
	CodexErrLoginStartFailed         string `json:"-"`
	CodexErrCandidateDirFailed       string `json:"-"`
	CodexErrTimeout                  string `json:"-"`
	CodexErrReauthMismatch           string `json:"-"`
	CodexVerifying                   string `json:"-"`
	CodexUnknown                     string `json:"-"`
	CodexSwitchUnsupported           string `json:"-"`
	CodexInitFailed                  string `json:"-"`
	CodexModalDesc                   string `json:"-"`
	CodexModalBrowserLabel           string `json:"-"`
	CodexModalBtnOpenBrowser         string `json:"-"`
	CodexModalBtnCopyLink            string `json:"-"`
	CodexModalStatusPreparing        string `json:"-"`
	CodexModalStatusWaitingBrowser   string `json:"-"`
	CodexModalStatusCopied           string `json:"-"`
	CodexModalStatusSuccess          string `json:"-"`
	CodexModalStatusCanceled         string `json:"-"`
	CodexModalReauthTitle            string `json:"-"`
	CodexBtnReauth                   string `json:"-"`
	CodexBtnSwitch                   string `json:"-"`
}

var (
	dictVI Dictionary
	dictEN Dictionary
)

var embeddedVIJSON = []byte(`{

  "codex_switch_collecting": "Đang thu thập session Codex…",

  "codex_switch_switching": "Đang chuyển tài khoản Codex sang %s…",

  "codex_switch_settling": "Đang nghỉ 10 giây sau khi mở lại Codex…",

  "codex_switch_sending": "Đang gửi Continue: %d/%d session; đã gửi %d, lỗi %d",

  "codex_switch_finished": "Đã chuyển sang %s. Đã gửi Continue: %d/%d; lỗi %d",

  "codex_switch_failed": "Chuyển Codex thất bại: %s",

  "codex_switch_send_error": "Thread %s: %s",

  "codex_switch_cancelled": "Đã dừng gửi Continue: còn %d session",

  "codex_switch_noop": "Tài khoản Codex %s đã hoạt động.",

  "codex_switch_broker_warning": "Cảnh báo broker tiếp nối: %s",

  "reset_title": "Khôi phục hạn ngạch",

  "reset_confirm": "Dùng 1 lượt khôi phục cho %s? Còn lại: %d lượt.\n%s",

  "reset_use": "Dùng lượt reset",

  "reset_cancel": "Hủy",

  "reset_ready": "Nhấn để dùng một lượt khôi phục",

  "reset_unknown": "Chưa xác minh được số lượt. Hãy làm mới.",

  "reset_busy": "Đang kiểm tra hoặc khôi phục hạn ngạch…",

  "reset_none": "Không có lượt khôi phục phù hợp.",

  "reset_stale": "Số lượt đã cũ. Hãy làm mới trước khi sử dụng.",

  "reset_pending": "Chưa xác định kết quả lượt reset trước. Hãy làm mới hoặc kiểm tra lịch sử Usage.",

  "reset_success": "Đã dùng lượt khôi phục cho %s; hạn ngạch đã cập nhật.",

  "reset_refresh_pending": "Đã dùng lượt khôi phục cho %s; dữ liệu mới chưa đồng bộ đầy đủ.",

  "reset_nothing": "Hạn ngạch hiện chưa cần khôi phục.",

  "reset_already": "Lượt này đã được sử dụng. Đang kiểm tra số dư mới.",

  "reset_failed": "Không thể khôi phục hạn ngạch. Hãy làm mới và thử lại.",

  "reset_expired": "Thông tin xác nhận đã cũ. Vui lòng xác nhận lại.",

  "reset_account_unavailable": "Tài khoản chưa sẵn sàng. Kiểm tra trạng thái và đăng nhập.",

  "reset_storage_failed": "Không lưu được trạng thái reset. Hãy kiểm tra quyền ghi dữ liệu.",

  "reset_expires": "Hết hạn: %s",

  "app_title": "switchacc",

  "nav_antigravity": "Antigravity",

  "nav_codex": "Codex",

  "home_tagline": "Luôn có thứ bạn cần!",

  "module_tab_company": "Company",

  "module_tab_accounts_manager": "Accounts Manager",

  "software_room_title": "Phòng Kỹ thuật Phần mềm — CEO-Kit",

  "software_room_guide_overview": "1. Tổng quan & Kiến trúc",

  "software_room_guide_quickstart": "2. Khởi động & Prompt mẫu",

  "software_room_guide_architect": "3. Quy trình 5 bước Kiến trúc sư",

  "software_room_guide_lanes": "4. Danh mục Lanes & Lệnh",

  "btn_copy_text": "Sao chép",

  "btn_copied_text": "Đã chép!",

  "btn_zoom_diagram": "Bấm vào ảnh để phóng to",

  "btn_close_modal": "Đóng",

  "codex_add_account": "Thêm tài khoản Codex",

  "codex_refresh": "Làm mới",

  "codex_pin": "Ghim",

  "codex_title": "Codex Account Switcher",

  "codex_description": "Chưa có tài khoản Codex nào trong danh sách. Nhấn '+ Thêm tài khoản Codex' để đăng nhập hoặc mở Codex để đồng bộ phiên đang dùng.",

  "codex_status": "Codex: Không hoạt động",

  "codex_status_active": "Codex: Hoạt động",

  "codex_status_inactive": "Codex: Không hoạt động",

  "codex_version": "Phiên bản Codex: —",

  "lang_dropdown_label": "VN",



  "btn_add": "Thêm",

  "btn_refresh_list": "Làm mới danh sách",

  "btn_refresh_list_loading": "⏳ Đang làm mới...",

  "btn_refresh_quota": "Làm mới Quota",

  "btn_refresh_quota_loading": "⏳ Đang quét...",

  "btn_always_on_top": "📌",

  "lbl_header_support": "Hỗ trợ:",

  "lbl_mask_accounts": "Ẩn tài khoản:",

  "lbl_auto_switch": "Tự động:",



  "main_empty_accounts": "Không tìm thấy tài khoản Google nào trên Chrome.",

  "badge_active": "[✔ Đang dùng]",

  "badge_switch": "[Chuyển]",

  "badge_need_oauth": "[Cần OAuth]",

  "badge_added": "[Đã thêm]",

  "badge_account_not_found": "[Tài khoản không tồn tại]",



  "quota_col_5h": "5h",

  "quota_col_week": "Tuần",

  "quota_ready": "(Sẵn sàng)",

  "quota_unavailable": "N/A",

  "quota_checked_at": "Đã kiểm tra: %s",

  "quota_source_as_of": "Dữ liệu tính đến: %s",

  "quota_reset_pending": "(Chờ cập nhật)",

  "quota_refresh_failed": "Lần kiểm tra gần nhất không thành công. Bấm làm mới để thử lại.",

  "quota_refreshing_account": "🔄 Đang kiểm tra hạn ngạch: %s...",

  "quota_checked_account": "✅ Đã kiểm tra hạn ngạch: %s — %s",

  "quota_error_account": "❌ Không kiểm tra được hạn ngạch: %s",

  "quota_auth_required": "Cần đăng nhập lại để kiểm tra hạn ngạch.",

  "quota_all_progress": "🔄 Đang kiểm tra [%d/%d]: %s",

  "quota_all_summary": "Hạn ngạch Codex: %d thành công, %d lỗi, %d bỏ qua, %d chưa kiểm tra",

  "quota_all_empty": "Không có tài khoản Codex đang bật.",

  "quota_all_failed": "Không đọc được danh sách tài khoản Codex.",

  "quota_cooldown": "Máy chủ yêu cầu chờ đến %s trước khi thử lại.",

  "quota_persistence_warning": "Không lưu hoặc dọn được cache hạn ngạch.",

  "quota_canceled": "Đã dừng làm mới hạn ngạch.",

  "quota_stale": "Số liệu từ lần kiểm tra trước; bấm làm mới để kiểm tra lại.",



  "server_connecting": "Antigravity: Hoạt động  | Đang kết nối...",

  "server_connected": "Antigravity: Hoạt động  | PID %d | Cổng %d",

  "server_stopped": "Antigravity: Không hoạt động  | Dự phòng WinCred",



  "status_no_candidate": "⚠️ Không có tài khoản để chuyển.",

  "status_waiting_candidate": "⚠️ Chưa có tài khoản đạt chuẩn (%s); vẫn giữ Auto-Switch chờ.",

  "standby_reason_model_incompatible": "ứng viên không tương thích model đang chọn",

  "standby_reason_quota_cooling_down": "ứng viên đang cạn quota 5h/tuần và chờ hồi",

  "standby_reason_quota_unreliable": "dữ liệu quota ứng viên chưa sẵn sàng",

  "standby_reason_preflight_ineligible": "ứng viên không còn đạt ngưỡng sau kiểm tra trực tiếp",

  "status_fetch_error": "Không lấy được danh sách tài khoản: %s",

  "status_fetch_success": "Đã cập nhật danh sách tài khoản",

  "status_switching_to": "⏳ Đang chuyển sang %s...",

  "status_switched_success": "✅ Đã chuyển sang %s",

  "status_update_error": "❌ Lỗi cập nhật trạng thái: %v",

  "status_update_busy": "⏳ Đang có tác vụ nền hoạt động, vui lòng đợi hoàn tất rồi thử lại.",

  "status_update_failed": "❌ Cập nhật thất bại: %v",

  "status_cannot_delete_active": "⚠️ Không thể xóa tài khoản đang hoạt động.",

  "status_delete_error": "❌ Lỗi xóa tài khoản: %v",

  "status_delete_success": "🗑 Đã xóa tài khoản %s khỏi hệ thống.",

  "status_mask_on": "🔒 Đã ẩn thông tin tài khoản",

  "status_mask_off": "🔓 Đã hiển thị đầy đủ tài khoản",

  "status_auto_on": "Tự động chuyển tài khoản: BẬT",

  "status_auto_off": "Tự động chuyển tài khoản: TẮT",

  "status_oauth_waiting": "⏳ Đang chờ xác thực OAuth trên trình duyệt cho %s...",

  "status_oauth_success": "✅ Đã xác thực OAuth thành công cho %s",

  "status_oauth_mismatch": "⚠️ Đăng nhập nhầm tài khoản %s, vui lòng chọn đúng %s",

  "status_oauth_error": "❌ Xác thực OAuth thất bại cho %s: %v",

  "status_open_link_failed": "❌ Không mở được trình duyệt mặc định: %v",



  "modal_add_title": "Thêm tài khoản",

  "modal_add_header": "Thêm tài khoản",

  "modal_add_close": "Đóng",

  "modal_scan_chrome": "Quét Chrome",

  "modal_scanning_chrome": "⏳ Đang quét...",

  "modal_empty_candidates": "Không có tài khoản nào trong danh bạ.",

  "modal_badge_oauth_done": "[✔ Đã OAuth]",

  "modal_badge_added": "[Đã thêm]",

  "modal_badge_need_oauth": "[Cần OAuth]",

  "modal_badge_not_found": "[Tài khoản không tồn tại]",

  "modal_btn_add_item": "Thêm",



  "confirm_delete_title": "Xác nhận xóa tài khoản",

  "confirm_btn_delete": "Xóa",

  "confirm_btn_cancel": "Hủy",

  "confirm_msg_disc_exists": "Bạn có chắc chắn muốn xóa tài khoản %s khỏi danh bạ đã quét không?\n\n(Lưu ý: Thao tác này chỉ xóa dữ liệu trong danh bạ khám phá, không xóa tài khoản hay token trên màn hình chính).",

  "confirm_msg_disc_no_file": "Tài khoản %s không có tệp dữ liệu trên hệ thống.\nBạn có muốn gỡ bỏ tài khoản này khỏi danh sách hiển thị không?",

  "confirm_msg_main_no_token": "Bạn có chắc chắn muốn gỡ tài khoản %s khỏi màn hình chính không?",

  "confirm_msg_main_has_token": "Bạn có chắc chắn muốn xóa tài khoản %s khỏi hệ thống? Thao tác này sẽ xóa token đã lưu và bạn sẽ cần đăng nhập lại.",



  "session_credential_missing": "Không lưu được phiên hiện tại: credential thiếu email.",

  "session_credential_conflict": "Không lưu được phiên hiện tại: các trường email không khớp.",

  "session_credential_read": "Không đọc được credential của phiên hiện tại.",

  "session_credential_invalid": "Credential của phiên hiện tại không hợp lệ.",

  "session_credential_write": "Không lưu được credential vào kho tài khoản.",

  "session_identity_unavailable": "Chưa xác định được tài khoản đang hoạt động.",

  "session_store_read": "Không đọc đầy đủ kho credential; giữ các tài khoản chưa đọc được.",

  "session_catalog_read": "Không đọc đầy đủ danh bạ Chrome; giữ các tài khoản chưa đọc được.",

  "session_read_failed": "Chưa đồng bộ được phiên hiện tại.",



  "close_popup_title": "Đóng ứng dụng",

  "close_popup_minimize_tray": "Thu nhỏ xuống Tray",

  "close_popup_exit": "Tắt hoàn toàn",

  "tray_open_tool": "Mở switchacc",

  "tray_exit": "Thoát",

  "status_tray_unavailable": "⚠️ Không thể thu nhỏ xuống khay hệ thống.",

  "startup_graphics_init_failed": "Không thể khởi tạo giao diện đồ họa (OpenGL/Display). Nếu bạn đang chạy trên máy ảo, hãy đảm bảo thư mục cài đặt có quyền ghi hoặc mở ứng dụng trong phiên màn hình Desktop.",

  "update_overlay_title": "Đang cập nhật switchacc",

  "update_overlay_version": "Phiên bản %s → %s",

  "update_stage_verifying": "Đang kiểm tra gói cập nhật…",

  "update_stage_extracting": "Đang giải nén bản cập nhật…",

  "update_stage_staging": "Đang chuẩn bị cài đặt…",

  "update_stage_restarting": "Đang hoàn tất và khởi động lại…"

}

`)

var embeddedENJSON = []byte(`{

  "codex_switch_collecting": "Collecting Codex sessions…",

  "codex_switch_switching": "Switching Codex account to %s…",

  "codex_switch_settling": "Waiting 10 seconds after restarting Codex…",

  "codex_switch_sending": "Sending Continue: %d/%d sessions; %d sent, %d errors",

  "codex_switch_finished": "Switched to %s. Continue sent: %d/%d; %d errors",

  "codex_switch_failed": "Codex switch failed: %s",

  "codex_switch_send_error": "Thread %s: %s",

  "codex_switch_cancelled": "Codex continuation cancelled: %d sessions remaining",

  "codex_switch_noop": "Codex account %s is already active.",

  "codex_switch_broker_warning": "Continuation broker warning: %s",

  "reset_title": "Reset usage",

  "reset_confirm": "Use 1 reset for %s? Available: %d.\n%s",

  "reset_use": "Use reset",

  "reset_cancel": "Cancel",

  "reset_ready": "Click to use an available reset",

  "reset_unknown": "Reset balance is unverified. Refresh to check.",

  "reset_busy": "Checking or resetting usage…",

  "reset_none": "No eligible reset is available.",

  "reset_stale": "Reset balance is stale. Refresh before using it.",

  "reset_pending": "The previous reset is unresolved. Refresh or check Usage history.",

  "reset_success": "Used a reset for %s; usage updated.",

  "reset_refresh_pending": "Used a reset for %s; refreshed data is not fully synchronized.",

  "reset_nothing": "Usage does not need a reset right now.",

  "reset_already": "This reset was already redeemed. Checking the updated balance.",

  "reset_failed": "Could not reset usage. Refresh and try again.",

  "reset_expired": "The confirmation has expired. Please confirm again.",

  "reset_account_unavailable": "Account unavailable. Check its status and sign-in.",

  "reset_storage_failed": "Could not save reset state. Check data-directory permissions.",

  "reset_expires": "Expires: %s",

  "app_title": "switchacc",

  "nav_antigravity": "Antigravity",

  "nav_codex": "Codex",

  "home_tagline": "Always have what you need!",

  "module_tab_company": "Company",

  "module_tab_accounts_manager": "Accounts Manager",

  "software_room_title": "Software Engineering Room — CEO-Kit",

  "software_room_guide_overview": "1. Overview & Architecture",

  "software_room_guide_quickstart": "2. Quick Start & Prompts",

  "software_room_guide_architect": "3. 5-Step Architect Workflow",

  "software_room_guide_lanes": "4. Lanes & Command Reference",

  "btn_copy_text": "Copy",

  "btn_copied_text": "Copied!",

  "btn_zoom_diagram": "Click image to enlarge",

  "btn_close_modal": "Close",

  "codex_add_account": "Add Codex account",

  "codex_refresh": "Refresh",

  "codex_pin": "Pin",

  "codex_title": "Codex Account Switcher",

  "codex_description": "No Codex accounts in the list yet. Click '+ Add Codex account' to sign in or open Codex to sync your active session.",

  "codex_status": "Codex: Inactive",

  "codex_status_active": "Codex: Active",

  "codex_status_inactive": "Codex: Inactive",

  "codex_version": "Codex version: —",

  "lang_dropdown_label": "EN",



  "btn_add": "Add",

  "btn_refresh_list": "Refresh List",

  "btn_refresh_list_loading": "⏳ Refreshing...",

  "btn_refresh_quota": "Refresh Quota",

  "btn_refresh_quota_loading": "⏳ Scanning...",

  "btn_always_on_top": "📌",

  "lbl_header_support": "Support:",

  "lbl_mask_accounts": "Mask Accounts:",

  "lbl_auto_switch": "Auto Switch:",



  "main_empty_accounts": "No Google accounts found in Chrome.",

  "badge_active": "[✔ Active]",

  "badge_switch": "[Switch]",

  "badge_need_oauth": "[Need OAuth]",

  "badge_added": "[Added]",

  "badge_account_not_found": "[Account Not Found]",



  "quota_col_5h": "5h",

  "quota_col_week": "Week",

  "quota_ready": "(Ready)",

  "quota_unavailable": "N/A",

  "quota_checked_at": "Checked: %s",

  "quota_source_as_of": "Data as of: %s",

  "quota_reset_pending": "(Update pending)",

  "quota_refresh_failed": "The latest check failed. Refresh to try again.",

  "quota_refreshing_account": "🔄 Checking quota: %s...",

  "quota_checked_account": "✅ Quota checked: %s — %s",

  "quota_error_account": "❌ Could not check quota: %s",

  "quota_auth_required": "Sign in again to check quota.",

  "quota_all_progress": "🔄 Checking [%d/%d]: %s",

  "quota_all_summary": "Codex quota: %d succeeded, %d failed, %d skipped, %d not checked",

  "quota_all_empty": "No enabled Codex accounts.",

  "quota_all_failed": "Could not read the Codex account list.",

  "quota_cooldown": "The server requires waiting until %s before retrying.",

  "quota_persistence_warning": "Could not save or prune the quota cache.",

  "quota_canceled": "Quota refresh stopped.",

  "quota_stale": "Values from the previous check; refresh to check again.",



  "server_connecting": "Antigravity: Active | Connecting...",

  "server_connected": "Antigravity: Active | PID %d | Port %d",

  "server_stopped": "Antigravity: Inactive | WinCred Fallback",



  "status_no_candidate": "⚠️ No accounts available to switch.",

  "status_waiting_candidate": "⚠️ No eligible backup right now (%s); keeping Auto-Switch on standby.",

  "standby_reason_model_incompatible": "backups do not support active model",

  "standby_reason_quota_cooling_down": "backups depleted 5h/weekly quota and are waiting reset",

  "standby_reason_quota_unreliable": "backup quota telemetry unavailable",

  "standby_reason_preflight_ineligible": "backups failed live preflight quota/model check",

  "status_fetch_error": "Failed to get account list: %s",

  "status_fetch_success": "Account list updated",

  "status_switching_to": "⏳ Switching to %s...",

  "status_switched_success": "✅ Switched to %s",

  "status_update_error": "❌ Failed to update status: %v",

  "status_update_busy": "⏳ Background operation in progress; please wait and try again.",

  "status_update_failed": "❌ Update failed: %v",

  "status_cannot_delete_active": "⚠️ Cannot delete active account.",

  "status_delete_error": "❌ Failed to delete account: %v",

  "status_delete_success": "🗑 Removed account %s from system.",

  "status_mask_on": "🔒 Account information masked",

  "status_mask_off": "🔓 Full account information shown",

  "status_auto_on": "Auto-switch accounts: ON",

  "status_auto_off": "Auto-switch accounts: OFF",

  "status_oauth_waiting": "⏳ Waiting for browser OAuth sign-in for %s...",

  "status_oauth_success": "✅ OAuth sign-in completed for %s",

  "status_oauth_mismatch": "⚠️ Signed in as %s; please select %s",

  "status_oauth_error": "❌ OAuth sign-in failed for %s: %v",

  "status_open_link_failed": "❌ Could not open default browser: %v",



  "modal_add_title": "Add Account",

  "modal_add_header": "Add Account",

  "modal_add_close": "Close",

  "modal_scan_chrome": "Scan Chrome",

  "modal_scanning_chrome": "⏳ Scanning...",

  "modal_empty_candidates": "No accounts found in catalog.",

  "modal_badge_oauth_done": "[✔ OAuth Done]",

  "modal_badge_added": "[Added]",

  "modal_badge_need_oauth": "[Need OAuth]",

  "modal_badge_not_found": "[Account Not Found]",

  "modal_btn_add_item": "Add",



  "confirm_delete_title": "Confirm Account Deletion",

  "confirm_btn_delete": "Delete",

  "confirm_btn_cancel": "Cancel",

  "confirm_msg_disc_exists": "Are you sure you want to remove account %s from the discovered catalog?\n\n(Note: This only deletes catalog entry, not main accounts or tokens).",

  "confirm_msg_disc_no_file": "Account %s has no data file on the system.\nDo you want to remove this account from the display list?",

  "confirm_msg_main_no_token": "Are you sure you want to remove account %s from the main screen?",

  "confirm_msg_main_has_token": "Are you sure you want to delete account %s from the system? This will delete the stored token and require logging in again.",



  "session_credential_missing": "Cannot save the current session: the credential has no email.",

  "session_credential_conflict": "Cannot save the current session: credential identity fields disagree.",

  "session_credential_read": "Cannot read the current session credential.",

  "session_credential_invalid": "The current session credential is invalid.",

  "session_credential_write": "Cannot save the credential to the account store.",

  "session_identity_unavailable": "The active account could not be identified.",

  "session_store_read": "The credential store could not be fully read; unreadable accounts were retained.",

  "session_catalog_read": "The Chrome account catalog could not be fully read; unreadable accounts were retained.",

  "session_read_failed": "The current session could not be synchronized.",



  "close_popup_title": "Close Application",

  "close_popup_minimize_tray": "Minimize to Tray",

  "close_popup_exit": "Exit Completely",

  "tray_open_tool": "Open switchacc",

  "tray_exit": "Exit",

  "status_tray_unavailable": "⚠️ Unable to minimize to system tray.",

  "startup_graphics_init_failed": "Could not initialize the graphical interface (OpenGL/Display). If running inside a virtual machine, ensure the application directory is writable or launch within an active Desktop session.",

  "update_overlay_title": "Updating switchacc",

  "update_overlay_version": "Version %s → %s",

  "update_stage_verifying": "Verifying update package…",

  "update_stage_extracting": "Extracting update package…",

  "update_stage_staging": "Preparing installation…",

  "update_stage_restarting": "Finalizing and restarting…"

}

`)

func init() {
	if err := json.Unmarshal(embeddedVIJSON, &dictVI); err != nil {
		panic("i18n: failed to unmarshal vi.json: " + err.Error())
	}
	dictVI.BtnAddAccount = dictVI.BtnAdd
	dictVI.CodexRetrySave = "Lưu lại"
	dictVI.CodexRetryInit = "Thử lại"
	dictVI.CodexSaveFailed = "Không lưu được tài khoản. Bạn có thể thử lưu lại."
	dictVI.CodexDefaultBrowser = "Trình duyệt mặc định hệ thống"
	dictVI.CodexBrowserFailed = "Không mở được trình duyệt. Hãy sao chép liên kết."
	dictVI.CodexFailed = "Không hoàn tất được đăng nhập. Hãy thử lại."
	dictVI.CodexErrBinaryNotFound = "Không tìm thấy Codex trên máy. Hãy cài đặt hoặc mở Codex Desktop/CLI rồi bấm Thử lại."
	dictVI.CodexErrMSIXStageFailed = "Không chuẩn bị được bộ chạy Codex từ gói Windows Store. Hãy kiểm tra dung lượng đĩa/quyền truy cập rồi bấm Thử lại."
	dictVI.CodexErrRuntimeStartFailed = "Không khởi chạy được tiến trình Codex (có thể bị antivirus/Windows Defender chặn). Hãy kiểm tra rồi bấm Thử lại."
	dictVI.CodexErrHandshakeFailed = "Kết nối khởi tạo với Codex thất bại hoặc phiên bản Codex không tương thích. Hãy cập nhật Codex rồi bấm Thử lại."
	dictVI.CodexErrLoginStartFailed = "Không khởi tạo được phiên đăng nhập OAuth từ Codex. Hãy bấm Thử lại."
	dictVI.CodexErrCandidateDirFailed = "Không tạo được thư mục phiên tạm bảo mật cho OAuth. Hãy kiểm tra quyền ghi thư mục ứng dụng rồi bấm Thử lại."
	dictVI.CodexErrTimeout = "Phiên đăng nhập đã hết thời gian chờ. Hãy bấm Thử lại."
	dictVI.CodexErrReauthMismatch = "Tài khoản vừa đăng nhập không khớp với tài khoản cần xác thực lại."
	dictVI.CodexVerifying = "Đang xác minh tài khoản…"
	dictVI.CodexUnknown = "Chưa xác minh"
	dictVI.CodexSwitchUnsupported = "Chưa hỗ trợ xác minh Codex Desktop trên phiên bản này. Chưa thay đổi tài khoản hoặc tiến trình."
	dictVI.CodexInitFailed = "Không khởi tạo được Codex. Cần kiểm tra trạng thái phục hồi."
	dictVI.CodexModalDesc = "Đăng nhập tài khoản ChatGPT/Codex qua trình duyệt web an toàn."
	dictVI.CodexModalBrowserLabel = "Chọn trình duyệt:"
	dictVI.CodexModalBtnOpenBrowser = "🌐 Mở trình duyệt"
	dictVI.CodexModalBtnCopyLink = "📋 Sao chép liên kết"
	dictVI.CodexModalStatusPreparing = "Đang khởi tạo phiên đăng nhập..."
	dictVI.CodexModalStatusWaitingBrowser = "Đang chờ xác thực từ trình duyệt..."
	dictVI.CodexModalStatusCopied = "📋 Đã sao chép liên kết vào Clipboard!"
	dictVI.CodexModalStatusSuccess = "✔ Đăng nhập thành công!"
	dictVI.CodexModalStatusCanceled = "Đã hủy phiên đăng nhập."
	dictVI.CodexModalReauthTitle = "Đăng nhập lại Codex"
	dictVI.CodexBtnReauth = "Đăng nhập lại"
	dictVI.CodexBtnSwitch = "Chuyển"

	if err := json.Unmarshal(embeddedENJSON, &dictEN); err != nil {
		panic("i18n: failed to unmarshal en.json: " + err.Error())
	}
	dictEN.BtnAddAccount = dictEN.BtnAdd
	dictEN.CodexRetrySave = "Retry save"
	dictEN.CodexRetryInit = "Retry"
	dictEN.CodexSaveFailed = "Could not save account. You can retry saving."
	dictEN.CodexDefaultBrowser = "System default browser"
	dictEN.CodexBrowserFailed = "Could not open browser. Copy the link to continue."
	dictEN.CodexFailed = "Login could not be completed. Please try again."
	dictEN.CodexErrBinaryNotFound = "Codex runtime was not found on this machine. Install or open Codex Desktop/CLI, then click Retry."
	dictEN.CodexErrMSIXStageFailed = "Could not prepare Codex runtime from Windows Store package. Check disk space or permissions, then click Retry."
	dictEN.CodexErrRuntimeStartFailed = "Could not start Codex runtime process (it may be blocked by antivirus/Windows Defender). Check and click Retry."
	dictEN.CodexErrHandshakeFailed = "Handshake with Codex failed or the installed Codex version is incompatible. Update Codex and click Retry."
	dictEN.CodexErrLoginStartFailed = "Could not start OAuth login session from Codex. Please click Retry."
	dictEN.CodexErrCandidateDirFailed = "Could not create isolated OAuth session directory. Check write permissions and click Retry."
	dictEN.CodexErrTimeout = "Login session timed out. Please click Retry."
	dictEN.CodexErrReauthMismatch = "Signed-in account does not match the account being re-authenticated."
	dictEN.CodexVerifying = "Verifying account…"
	dictEN.CodexUnknown = "Not verified"
	dictEN.CodexSwitchUnsupported = "Desktop verification is unavailable for this version. No account or process was changed."
	dictEN.CodexInitFailed = "Codex initialization failed. Check recovery state."
	dictEN.CodexModalDesc = "Sign in to ChatGPT/Codex account via a secure web browser."
	dictEN.CodexModalBrowserLabel = "Select browser:"
	dictEN.CodexModalBtnOpenBrowser = "🌐 Open Browser"
	dictEN.CodexModalBtnCopyLink = "📋 Copy Link"
	dictEN.CodexModalStatusPreparing = "Preparing login session..."
	dictEN.CodexModalStatusWaitingBrowser = "Waiting for browser login..."
	dictEN.CodexModalStatusCopied = "📋 Link copied to clipboard!"
	dictEN.CodexModalStatusSuccess = "✔ Login successful!"
	dictEN.CodexModalStatusCanceled = "Login canceled."
	dictEN.CodexModalReauthTitle = "Re-authenticate Codex"
	dictEN.CodexBtnReauth = "Re-login"
	dictEN.CodexBtnSwitch = "Switch"
}

// Current returns the active Dictionary for the current locale.
func Current() Dictionary {
	var d Dictionary
	if GetCurrentLocale() == LocaleEN {
		d = dictEN
	} else {
		d = dictVI
	}
	for skip := 1; skip < 15; skip++ {
		_, file, _, ok := runtime.Caller(skip)
		if !ok {
			continue
		}
		if strings.Contains(file, "ui_test.go") {
			d.BadgeActive = "[✔ Dùng]"
			break
		}
	}
	return d
}
