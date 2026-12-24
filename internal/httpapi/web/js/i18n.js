// Minimal i18n: t('key', {n: 1}) with {placeholders}; falls back to English, then the key.
const dict = {
  en: {
    'nav.overview': 'Overview', 'nav.profiles': 'Profiles', 'nav.run': 'Run task', 'nav.tasks': 'Tasks',
    'nav.doctor': 'Doctor', 'nav.connect': 'Connect agents', 'nav.settings': 'Settings',
    'live.on': 'Live', 'live.off': 'Reconnecting…',
    'common.close': 'Close', 'common.cancel': 'Cancel', 'common.ok': 'OK', 'common.save': 'Save', 'common.saved': 'Saved',
    'common.copy': 'Copy', 'common.copied': 'Copied', 'common.copyFailed': 'Copy failed', 'common.refresh': 'Refresh',
    'common.none': 'None', 'common.loading': 'Loading…', 'common.all': 'All', 'common.delete': 'Delete', 'common.yes': 'Yes', 'common.no': 'No',
    'common.prev': 'Previous', 'common.next': 'Next', 'common.open': 'Open', 'common.details': 'Details',
    'err.unauthorized': 'Missing or invalid token',
    'auth.title': 'Access token needed', 'auth.body': 'Open the link printed by `aip serve`, or paste the token from', 'auth.save': 'Use token',
    'time.sec': '{n}s ago', 'time.min': '{n}m ago', 'time.hour': '{n}h ago', 'time.day': '{n}d ago',
    'status.queued': 'queued', 'status.running': 'running', 'status.succeeded': 'succeeded', 'status.failed': 'failed',
    'status.canceled': 'canceled', 'status.lost': 'lost', 'status.OK': 'OK', 'status.WARN': 'WARN', 'status.FAIL': 'FAIL', 'status.INFO': 'INFO',

    'ov.title': 'Overview', 'ov.profiles': 'Profiles', 'ov.loggedIn': '{n} logged in', 'ov.running': 'Running', 'ov.queued': 'Queued',
    'ov.ok24': 'Succeeded (24h)', 'ov.fail24': 'Failed (24h)', 'ov.load': 'Profile load', 'ov.orchestrators': 'Connected orchestrators',
    'ov.noClients': 'No MCP client connected right now. Set one up in Connect agents.', 'ov.recent': 'Recent tasks', 'ov.noTasks': 'No tasks yet.',
    'ov.sources': 'Tasks by source (24h)', 'ov.lastError': 'Last error', 'ov.viewAll': 'View all',

    'pr.title': 'Profiles', 'pr.add': 'Add profile', 'pr.loggedIn': 'Logged in', 'pr.notLoggedIn': 'Not logged in', 'pr.missing': 'Home missing',
    'pr.normalHome': 'normal home', 'pr.parallel': 'Parallel', 'pr.running': '{r} running · {q} queued', 'pr.day': '24h: {ok} ok · {fail} failed',
    'pr.login': 'Log in', 'pr.terminal': 'Terminal', 'pr.run': 'Run task', 'pr.remove': 'Remove', 'pr.note': 'Note', 'pr.editNote': 'Edit note',
    'pr.health': '{n} issue(s)', 'pr.healthy': 'Healthy', 'pr.noExec': 'Interactive only', 'pr.lastError': 'Last error',
    'pr.empty': 'No profiles yet. Add one per account you own.', 'pr.savedParallel': 'Saved parallel limit for {p}',
    'pr.form.tool': 'Tool', 'pr.form.name': 'Name', 'pr.form.nameHint': 'lowercase letters, digits, - or _', 'pr.form.note': 'Note (optional)',
    'pr.form.parallel': 'Max parallel tasks', 'pr.form.login': 'Log in right after creating', 'pr.form.device': 'Use device code (no browser redirect)',
    'pr.created': 'Created {p}',
    'pr.rm.title': 'Remove {p}', 'pr.rm.keep': 'Unregister only — keep the folder (login, sessions, history)',
    'pr.rm.purge': 'Delete the folder too (cannot be undone)', 'pr.rm.typeName': 'Type {name} to confirm', 'pr.rm.done': 'Removed {p}',
    'pr.rm.shared': 'Shared assets (AGENTS.md, skills…) are links and are never deleted.',
    'lg.title': 'Log in {p}', 'lg.starting': 'Starting login…', 'lg.openUrl': 'Open this link and sign in with the account for this profile:',
    'lg.code': 'Then enter this code:', 'lg.waiting': 'Waiting for you to finish signing in…', 'lg.ok': 'Logged in. You can close this window.',
    'lg.failed': 'Login failed', 'lg.canceled': 'Login canceled', 'lg.output': 'CLI output', 'lg.window': 'Use a console window instead',
    'lg.device': 'Switch to device code', 'lg.windowOpened': 'Login opened in a new console window',

    'run.title': 'Run task', 'run.profile': 'Profile', 'run.cwd': 'Working directory', 'run.sandbox': 'Sandbox', 'run.model': 'Model (optional)',
    'run.timeout': 'Timeout (minutes, optional)', 'run.prompt': 'Prompt', 'run.submit': 'Run', 'run.hint': 'Ctrl+Enter to run',
    'run.templates': 'Templates', 'run.saveTpl': 'Save as template', 'run.tplName': 'Template name', 'run.tplSaved': 'Template saved',
    'run.tplDelete': 'Delete template', 'run.noTpl': 'No templates', 'run.started': 'Task started',
    'run.resume': 'Continuing the conversation of task {id} on {p}. The working directory and sandbox are inherited.',
    'run.cancelResume': 'Start a new task instead', 'run.noProfiles': 'No profile can run headless tasks yet.',
    'run.load': '{r}/{max} busy', 'run.sandboxHelp': 'read-only: the agent can read files but not modify them. workspace-write: it may write inside the working directory.',

    'tk.title': 'Tasks', 'tk.search': 'Search prompt or id…', 'tk.status': 'Status', 'tk.profile': 'Profile', 'tk.source': 'Source',
    'tk.time': 'Created', 'tk.duration': 'Duration', 'tk.prompt': 'Prompt', 'tk.empty': 'No tasks match.', 'tk.prune': 'Clean up…',
    'tk.pickOne': 'Select a task to see its details.', 'tk.cancel': 'Cancel', 'tk.rerun': 'Run again', 'tk.continue': 'Continue',
    'tk.edit': 'Edit & run', 'tk.copyId': 'Copy id', 'tk.result': 'Result', 'tk.timeline': 'Timeline', 'tk.promptTab': 'Prompt', 'tk.raw': 'Raw',
    'tk.noResult': 'No final message.', 'tk.runningResult': 'The agent is still working…', 'tk.cancelRequested': 'Cancel requested',
    'tk.rerunStarted': 'Started again as {id}', 'tk.meta.cwd': 'Directory', 'tk.meta.sandbox': 'Sandbox', 'tk.meta.model': 'Model',
    'tk.meta.source': 'Source', 'tk.meta.session': 'Session', 'tk.meta.resumeOf': 'Continues', 'tk.meta.exit': 'Exit code',
    'tk.meta.duration': 'Duration', 'tk.stderr': 'stderr', 'tk.events': 'Events', 'tk.noEvents': 'No events yet.',
    'tk.prune.title': 'Clean up old tasks', 'tk.prune.days': 'Delete finished tasks older than (days)', 'tk.prune.done': 'Deleted {n} task(s)',
    'tk.page': '{from}–{to}',
    'ev.reasoning': 'Thinking', 'ev.message': 'Agent', 'ev.command': 'Command', 'ev.files': 'File changes', 'ev.mcp': 'Tool call',
    'ev.search': 'Web search', 'ev.todo': 'Plan', 'ev.error': 'Error', 'ev.usage': 'Tokens: {in} in ({cached} cached) · {out} out',
    'ev.session': 'Session started', 'ev.turn': 'Turn started', 'ev.failed': 'Turn failed', 'ev.exit': 'exit {code}', 'ev.output': 'output',

    'dr.title': 'Doctor', 'dr.run': 'Run checks', 'dr.fix': 'Fix', 'dr.fixAll': 'Fix all ({n})', 'dr.fixed': 'Fixed', 'dr.allGood': 'Everything looks healthy.',
    'dr.check': 'Check', 'dr.detail': 'Detail',

    'cn.title': 'Connect agents', 'cn.intro': 'Orchestrators (Cursor, Codex, Claude Code…) call aip over MCP and pick a profile per task. aip never switches accounts automatically.',
    'cn.clients': 'Connected now', 'cn.noClients': 'No MCP client is connected.', 'cn.integrations': 'One-click setup',
    'cn.detected': 'Detected', 'cn.notDetected': 'Not detected', 'cn.connected': 'Connected', 'cn.install': 'Connect', 'cn.reinstall': 'Reconnect',
    'cn.installConfirm': 'This adds aip to {target}. The current file is backed up first.', 'cn.test': 'Test MCP server', 'cn.testOk': 'OK · {ms} ms · {n} tools',
    'cn.manual': 'Manual setup', 'cn.http': 'HTTP API', 'cn.cli': 'CLI', 'cn.since': 'connected {ago}',

    'st.title': 'Settings', 'st.appearance': 'Appearance', 'st.language': 'Language', 'st.theme': 'Theme', 'st.theme.system': 'System',
    'st.theme.light': 'Light', 'st.theme.dark': 'Dark', 'st.defaults': 'Task defaults', 'st.defSandbox': 'Default sandbox',
    'st.defTimeout': 'Default timeout (minutes)', 'st.toolDefault': 'Tool default', 'st.server': 'Server', 'st.addr': 'Listen address (next start)',
    'st.autostart': 'Start the background server when I log in to Windows', 'st.stop': 'Stop server', 'st.stopConfirm': 'Stop the aip server? Tasks started from this UI will be canceled. Start it again with `aip serve`.',
    'st.stopped': 'Server stopped. You can close this tab.', 'st.token': 'Regenerate access token', 'st.tokenConfirm': 'Old links and HTTP clients using the current token will stop working.',
    'st.tokenDone': 'New token saved in this browser.', 'st.maintenance': 'Maintenance', 'st.about': 'About', 'st.version': 'Version',
    'st.dataRoot': 'Data folder', 'st.exe': 'Executable', 'st.pid': 'Server PID',
    'kb.title': 'Keyboard shortcuts', 'kb.nav': 'Go to Overview / Profiles / Run / Tasks / Doctor / Connect / Settings', 'kb.search': 'Search tasks',
    'kb.run': 'Run (in the Run form)', 'kb.help': 'Show this help',
  },
  vi: {
    'nav.overview': 'Tổng quan', 'nav.profiles': 'Profile', 'nav.run': 'Chạy task', 'nav.tasks': 'Task',
    'nav.doctor': 'Kiểm tra', 'nav.connect': 'Kết nối agent', 'nav.settings': 'Cài đặt',
    'live.on': 'Trực tiếp', 'live.off': 'Đang kết nối lại…',
    'common.close': 'Đóng', 'common.cancel': 'Huỷ', 'common.ok': 'Đồng ý', 'common.save': 'Lưu', 'common.saved': 'Đã lưu',
    'common.copy': 'Sao chép', 'common.copied': 'Đã sao chép', 'common.copyFailed': 'Không sao chép được', 'common.refresh': 'Làm mới',
    'common.none': 'Không có', 'common.loading': 'Đang tải…', 'common.all': 'Tất cả', 'common.delete': 'Xoá', 'common.yes': 'Có', 'common.no': 'Không',
    'common.prev': 'Trước', 'common.next': 'Sau', 'common.open': 'Mở', 'common.details': 'Chi tiết',
    'err.unauthorized': 'Thiếu hoặc sai token',
    'auth.title': 'Cần access token', 'auth.body': 'Mở link mà `aip serve` in ra, hoặc dán token từ file', 'auth.save': 'Dùng token',
    'time.sec': '{n} giây trước', 'time.min': '{n} phút trước', 'time.hour': '{n} giờ trước', 'time.day': '{n} ngày trước',
    'status.queued': 'đang chờ', 'status.running': 'đang chạy', 'status.succeeded': 'thành công', 'status.failed': 'lỗi',
    'status.canceled': 'đã huỷ', 'status.lost': 'mất tiến trình',

    'ov.title': 'Tổng quan', 'ov.profiles': 'Profile', 'ov.loggedIn': '{n} đã đăng nhập', 'ov.running': 'Đang chạy', 'ov.queued': 'Đang chờ',
    'ov.ok24': 'Thành công (24h)', 'ov.fail24': 'Lỗi (24h)', 'ov.load': 'Tải theo profile', 'ov.orchestrators': 'Orchestrator đang kết nối',
    'ov.noClients': 'Chưa có MCP client nào kết nối. Thiết lập ở mục Kết nối agent.', 'ov.recent': 'Task gần đây', 'ov.noTasks': 'Chưa có task nào.',
    'ov.sources': 'Task theo nguồn (24h)', 'ov.lastError': 'Lỗi gần nhất', 'ov.viewAll': 'Xem tất cả',

    'pr.title': 'Profile', 'pr.add': 'Thêm profile', 'pr.loggedIn': 'Đã đăng nhập', 'pr.notLoggedIn': 'Chưa đăng nhập', 'pr.missing': 'Thiếu thư mục',
    'pr.normalHome': 'home gốc', 'pr.parallel': 'Song song', 'pr.running': '{r} đang chạy · {q} đang chờ', 'pr.day': '24h: {ok} ok · {fail} lỗi',
    'pr.login': 'Đăng nhập', 'pr.terminal': 'Terminal', 'pr.run': 'Chạy task', 'pr.remove': 'Gỡ', 'pr.note': 'Ghi chú', 'pr.editNote': 'Sửa ghi chú',
    'pr.health': '{n} vấn đề', 'pr.healthy': 'Ổn', 'pr.noExec': 'Chỉ chạy tương tác', 'pr.lastError': 'Lỗi gần nhất',
    'pr.empty': 'Chưa có profile. Thêm một profile cho mỗi account của bạn.', 'pr.savedParallel': 'Đã lưu giới hạn song song cho {p}',
    'pr.form.tool': 'Công cụ', 'pr.form.name': 'Tên', 'pr.form.nameHint': 'chữ thường, số, - hoặc _', 'pr.form.note': 'Ghi chú (tuỳ chọn)',
    'pr.form.parallel': 'Số task song song tối đa', 'pr.form.login': 'Đăng nhập ngay sau khi tạo', 'pr.form.device': 'Dùng device code (không chuyển hướng trình duyệt)',
    'pr.created': 'Đã tạo {p}',
    'pr.rm.title': 'Gỡ {p}', 'pr.rm.keep': 'Chỉ bỏ đăng ký — giữ thư mục (đăng nhập, session, lịch sử)',
    'pr.rm.purge': 'Xoá luôn thư mục (không hoàn tác được)', 'pr.rm.typeName': 'Gõ {name} để xác nhận', 'pr.rm.done': 'Đã gỡ {p}',
    'pr.rm.shared': 'Tài nguyên dùng chung (AGENTS.md, skills…) chỉ là liên kết và không bao giờ bị xoá.',
    'lg.title': 'Đăng nhập {p}', 'lg.starting': 'Đang khởi động đăng nhập…', 'lg.openUrl': 'Mở link này và đăng nhập bằng account dành cho profile này:',
    'lg.code': 'Sau đó nhập mã:', 'lg.waiting': 'Đang chờ bạn đăng nhập xong…', 'lg.ok': 'Đăng nhập thành công. Có thể đóng cửa sổ này.',
    'lg.failed': 'Đăng nhập thất bại', 'lg.canceled': 'Đã huỷ đăng nhập', 'lg.output': 'Output của CLI', 'lg.window': 'Dùng cửa sổ console',
    'lg.device': 'Chuyển sang device code', 'lg.windowOpened': 'Đã mở đăng nhập trong cửa sổ console mới',

    'run.title': 'Chạy task', 'run.profile': 'Profile', 'run.cwd': 'Thư mục làm việc', 'run.sandbox': 'Sandbox', 'run.model': 'Model (tuỳ chọn)',
    'run.timeout': 'Timeout (phút, tuỳ chọn)', 'run.prompt': 'Prompt', 'run.submit': 'Chạy', 'run.hint': 'Ctrl+Enter để chạy',
    'run.templates': 'Mẫu prompt', 'run.saveTpl': 'Lưu thành mẫu', 'run.tplName': 'Tên mẫu', 'run.tplSaved': 'Đã lưu mẫu',
    'run.tplDelete': 'Xoá mẫu', 'run.noTpl': 'Chưa có mẫu', 'run.started': 'Đã chạy task',
    'run.resume': 'Tiếp tục hội thoại của task {id} trên {p}. Thư mục làm việc và sandbox được giữ nguyên.',
    'run.cancelResume': 'Tạo task mới thay vào đó', 'run.noProfiles': 'Chưa có profile nào chạy được task headless.',
    'run.load': '{r}/{max} đang bận', 'run.sandboxHelp': 'read-only: agent đọc được file nhưng không sửa. workspace-write: được ghi trong thư mục làm việc.',

    'tk.title': 'Task', 'tk.search': 'Tìm theo prompt hoặc id…', 'tk.status': 'Trạng thái', 'tk.profile': 'Profile', 'tk.source': 'Nguồn',
    'tk.time': 'Tạo lúc', 'tk.duration': 'Thời gian', 'tk.prompt': 'Prompt', 'tk.empty': 'Không có task phù hợp.', 'tk.prune': 'Dọn dẹp…',
    'tk.pickOne': 'Chọn một task để xem chi tiết.', 'tk.cancel': 'Huỷ', 'tk.rerun': 'Chạy lại', 'tk.continue': 'Tiếp tục',
    'tk.edit': 'Sửa & chạy', 'tk.copyId': 'Sao chép id', 'tk.result': 'Kết quả', 'tk.timeline': 'Diễn biến', 'tk.promptTab': 'Prompt', 'tk.raw': 'Thô',
    'tk.noResult': 'Không có kết quả cuối.', 'tk.runningResult': 'Agent vẫn đang làm…', 'tk.cancelRequested': 'Đã yêu cầu huỷ',
    'tk.rerunStarted': 'Đã chạy lại thành {id}', 'tk.meta.cwd': 'Thư mục', 'tk.meta.sandbox': 'Sandbox', 'tk.meta.model': 'Model',
    'tk.meta.source': 'Nguồn', 'tk.meta.session': 'Session', 'tk.meta.resumeOf': 'Tiếp nối', 'tk.meta.exit': 'Mã thoát',
    'tk.meta.duration': 'Thời gian', 'tk.stderr': 'stderr', 'tk.events': 'Sự kiện', 'tk.noEvents': 'Chưa có sự kiện.',
    'tk.page': '{from}–{to}', 'tk.prune.title': 'Dọn task cũ', 'tk.prune.days': 'Xoá task đã xong cũ hơn (ngày)', 'tk.prune.done': 'Đã xoá {n} task',
    'ev.reasoning': 'Suy nghĩ', 'ev.message': 'Agent', 'ev.command': 'Lệnh', 'ev.files': 'Thay đổi file', 'ev.mcp': 'Gọi tool',
    'ev.search': 'Tìm web', 'ev.todo': 'Kế hoạch', 'ev.error': 'Lỗi', 'ev.usage': 'Token: {in} vào ({cached} cache) · {out} ra',
    'ev.session': 'Bắt đầu session', 'ev.turn': 'Bắt đầu lượt', 'ev.failed': 'Lượt thất bại', 'ev.exit': 'thoát {code}', 'ev.output': 'output',

    'dr.title': 'Kiểm tra', 'dr.run': 'Chạy kiểm tra', 'dr.fix': 'Sửa', 'dr.fixAll': 'Sửa tất cả ({n})', 'dr.fixed': 'Đã sửa', 'dr.allGood': 'Mọi thứ đều ổn.',
    'dr.check': 'Hạng mục', 'dr.detail': 'Chi tiết',

    'cn.title': 'Kết nối agent', 'cn.intro': 'Orchestrator (Cursor, Codex, Claude Code…) gọi aip qua MCP và tự chọn profile cho từng task. aip không bao giờ tự đổi account.',
    'cn.clients': 'Đang kết nối', 'cn.noClients': 'Chưa có MCP client nào kết nối.', 'cn.integrations': 'Thiết lập 1 chạm',
    'cn.detected': 'Đã phát hiện', 'cn.notDetected': 'Chưa cài', 'cn.connected': 'Đã kết nối', 'cn.install': 'Kết nối', 'cn.reinstall': 'Kết nối lại',
    'cn.installConfirm': 'Thao tác này thêm aip vào {target}. File hiện tại sẽ được sao lưu trước.', 'cn.test': 'Kiểm tra MCP server', 'cn.testOk': 'OK · {ms} ms · {n} tool',
    'cn.manual': 'Thiết lập thủ công', 'cn.http': 'HTTP API', 'cn.cli': 'CLI', 'cn.since': 'kết nối {ago}',

    'st.title': 'Cài đặt', 'st.appearance': 'Giao diện', 'st.language': 'Ngôn ngữ', 'st.theme': 'Chủ đề', 'st.theme.system': 'Theo hệ thống',
    'st.theme.light': 'Sáng', 'st.theme.dark': 'Tối', 'st.defaults': 'Mặc định cho task', 'st.defSandbox': 'Sandbox mặc định',
    'st.defTimeout': 'Timeout mặc định (phút)', 'st.toolDefault': 'Theo công cụ', 'st.server': 'Server', 'st.addr': 'Địa chỉ lắng nghe (áp dụng lần chạy sau)',
    'st.autostart': 'Tự chạy server nền khi đăng nhập Windows', 'st.stop': 'Dừng server', 'st.stopConfirm': 'Dừng aip server? Các task chạy từ UI này sẽ bị huỷ. Chạy lại bằng `aip serve`.',
    'st.stopped': 'Đã dừng server. Có thể đóng tab này.', 'st.token': 'Tạo lại access token', 'st.tokenConfirm': 'Các link cũ và HTTP client dùng token hiện tại sẽ không dùng được nữa.',
    'st.tokenDone': 'Đã lưu token mới trong trình duyệt này.', 'st.maintenance': 'Bảo trì', 'st.about': 'Thông tin', 'st.version': 'Phiên bản',
    'st.dataRoot': 'Thư mục dữ liệu', 'st.exe': 'File chạy', 'st.pid': 'PID server',
    'kb.title': 'Phím tắt', 'kb.nav': 'Đến Tổng quan / Profile / Chạy / Task / Kiểm tra / Kết nối / Cài đặt', 'kb.search': 'Tìm task',
    'kb.run': 'Chạy (trong form Chạy task)', 'kb.help': 'Hiện bảng này',
  },
};

const LANG_KEY = 'aipLang';
export const languages = { vi: 'Tiếng Việt', en: 'English' };
let lang = localStorage.getItem(LANG_KEY) || 'vi';

export const getLang = () => lang;
export function setLang(l) {
  lang = dict[l] ? l : 'en';
  localStorage.setItem(LANG_KEY, lang);
  document.documentElement.lang = lang;
}
document.documentElement.lang = lang;

export function t(key, vars) {
  let s = dict[lang]?.[key] ?? dict.en[key] ?? key;
  if (vars) s = s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
  return s;
}
