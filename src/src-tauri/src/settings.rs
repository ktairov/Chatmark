use serde::{Deserialize, Serialize};
use std::{
    collections::BTreeMap,
    fs,
    io::Write,
    path::{Path, PathBuf},
    sync::Mutex,
};
use tauri::{AppHandle, Manager, State};
use tempfile::NamedTempFile;
use uuid::Uuid;

use crate::{conversations::{archive_dir, assets_dir, ensure_layout}, crypto::UnlockedChats, state::WorkspaceState};

pub(crate) const DEFAULT_COMPACT_PROMPT: &str = include_str!("../prompts/compact.md");
const LEGACY_COMPACT_PROMPT: &str = "Summarize the selected conversation range faithfully. Preserve decisions, constraints, unresolved questions, important facts, file paths, commands, and next steps. Remove repetition and conversational filler. Do not invent information.";

#[derive(Default)]
pub(crate) struct SettingsWriteState(Mutex<()>);

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "snake_case")]
pub(crate) enum ProviderKind {
    Ollama,
    Openrouter,
    Openai,
    Chatgpt,
    Anthropic,
    Gemini,
    OpenaiCompatible,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub(crate) struct ProviderConnection {
    pub id: String,
    pub name: String,
    pub kind: ProviderKind,
    pub base_url: String,
    #[serde(default)]
    pub api_key: String,
    #[serde(default)]
    pub models: Vec<String>,
    #[serde(default)]
    pub model_names: BTreeMap<String, String>,
    #[serde(default)]
    pub context_windows: BTreeMap<String, u64>,
    #[serde(default)]
    pub default_model: Option<String>,
    #[serde(default)]
    pub headers: BTreeMap<String, String>,
    #[serde(default = "default_timeout")]
    pub timeout_seconds: u64,
    #[serde(default)]
    pub thinking_modes: Vec<String>,
    #[serde(default)]
    pub local: bool,
}

fn default_timeout() -> u64 {
    120
}

#[derive(Debug, Clone, Serialize, Deserialize)]
struct StoredSettings {
    #[serde(default = "default_language")]
    language: String,
    workspace_root: String,
    #[serde(default)]
    workspace_roots: Vec<String>,
    #[serde(default)]
    default_provider: Option<String>,
    #[serde(default)]
    default_model: Option<String>,
    #[serde(default)]
    providers: Vec<ProviderConnection>,
    #[serde(default)]
    brave_search_key: String,
    #[serde(default = "default_compact_prompt")]
    compact_prompt: String,
    #[serde(default)]
    keybindings: BTreeMap<String, String>,
    #[serde(default = "default_color_mode")]
    color_mode: String,
    #[serde(default = "default_day_theme")]
    day_theme: String,
    #[serde(default = "default_night_theme")]
    night_theme: String,
    #[serde(default = "default_font")]
    ui_font: String,
    #[serde(default = "default_font")]
    reading_font: String,
    #[serde(default = "default_sidebar_font_size")]
    sidebar_font_size: u16,
    #[serde(default = "default_content_font_size")]
    content_font_size: u16,
    #[serde(default = "default_content_width")]
    content_width: u16,
}

fn default_compact_prompt() -> String {
    DEFAULT_COMPACT_PROMPT.into()
}
fn default_language() -> String { "system".into() }
fn default_color_mode() -> String {
    "system".into()
}
fn default_day_theme() -> String {
    "ayu".into()
}
fn default_night_theme() -> String {
    "mariana".into()
}
fn default_font() -> String {
    "system".into()
}
fn default_sidebar_font_size() -> u16 {
    13
}
fn default_content_font_size() -> u16 {
    16
}
fn default_content_width() -> u16 {
    860
}
fn allowed(value: String, values: &[&str], fallback: &str) -> String {
    if values.contains(&value.as_str()) {
        value
    } else {
        fallback.into()
    }
}

#[derive(Debug, Clone, Serialize)]
pub(crate) struct ProviderView {
    pub id: String,
    pub name: String,
    pub kind: ProviderKind,
    pub base_url: String,
    pub has_api_key: bool,
    pub models: Vec<String>,
    pub model_names: BTreeMap<String, String>,
    pub context_windows: BTreeMap<String, u64>,
    pub default_model: Option<String>,
    pub headers: BTreeMap<String, String>,
    pub timeout_seconds: u64,
    pub thinking_modes: Vec<String>,
    pub local: bool,
}

impl From<&ProviderConnection> for ProviderView {
    fn from(value: &ProviderConnection) -> Self {
        Self {
            id: value.id.clone(),
            name: value.name.clone(),
            kind: value.kind.clone(),
            base_url: value.base_url.clone(),
            has_api_key: !value.api_key.is_empty(),
            models: value.models.clone(),
            model_names: value.model_names.clone(),
            context_windows: value.context_windows.clone(),
            default_model: value.default_model.clone(),
            headers: value.headers.clone(),
            timeout_seconds: value.timeout_seconds,
            thinking_modes: value.thinking_modes.clone(),
            local: value.local,
        }
    }
}

#[derive(Debug, Clone, Serialize)]
pub(crate) struct SettingsView {
    pub language: String,
    pub workspace_root: String,
    pub workspace_roots: Vec<String>,
    pub default_provider: Option<String>,
    pub default_model: Option<String>,
    pub providers: Vec<ProviderView>,
    pub has_brave_search_key: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub brave_search_key_hint: Option<String>,
    pub compact_prompt: String,
    pub keybindings: BTreeMap<String, String>,
    pub color_mode: String,
    pub day_theme: String,
    pub night_theme: String,
    pub ui_font: String,
    pub reading_font: String,
    pub sidebar_font_size: u16,
    pub content_font_size: u16,
    pub content_width: u16,
}

#[derive(Debug, Clone, Deserialize)]
pub(crate) struct ProviderInput {
    pub id: Option<String>,
    pub name: String,
    pub kind: ProviderKind,
    pub base_url: String,
    pub api_key: Option<String>,
    #[serde(default)]
    pub remove_api_key: bool,
    #[serde(default)]
    pub models: Vec<String>,
    #[serde(default)]
    pub model_names: BTreeMap<String, String>,
    #[serde(default)]
    pub context_windows: BTreeMap<String, u64>,
    pub default_model: Option<String>,
    #[serde(default)]
    pub headers: BTreeMap<String, String>,
    #[serde(default = "default_timeout")]
    pub timeout_seconds: u64,
    #[serde(default)]
    pub thinking_modes: Vec<String>,
    #[serde(default)]
    pub local: bool,
}

#[derive(Debug, Deserialize)]
pub(crate) struct SettingsInput {
    #[serde(default = "default_language")]
    pub language: String,
    pub workspace_root: String,
    #[serde(default)]
    pub workspace_roots: Vec<String>,
    #[serde(default)]
    pub default_provider: Option<String>,
    #[serde(default)]
    pub default_model: Option<String>,
    pub providers: Vec<ProviderInput>,
    #[serde(default)]
    pub brave_search_key: Option<String>,
    #[serde(default)]
    pub remove_brave_search_key: bool,
    pub compact_prompt: String,
    #[serde(default)]
    pub keybindings: BTreeMap<String, String>,
    pub color_mode: String,
    pub day_theme: String,
    pub night_theme: String,
    pub ui_font: String,
    pub reading_font: String,
    pub sidebar_font_size: u16,
    pub content_font_size: u16,
    pub content_width: u16,
}

pub(crate) fn settings_path(app: &AppHandle) -> Result<PathBuf, String> {
    let directory = app.path().app_config_dir().map_err(|e| e.to_string())?;
    fs::create_dir_all(&directory).map_err(|e| e.to_string())?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        fs::set_permissions(&directory, fs::Permissions::from_mode(0o700))
            .map_err(|e| e.to_string())?;
    }
    Ok(directory.join("settings.json"))
}

fn default_root(app: &AppHandle) -> PathBuf {
    app.path()
        .document_dir()
        .unwrap_or_else(|_| {
            app.path()
                .app_data_dir()
                .unwrap_or_else(|_| PathBuf::from("."))
        })
        .join("ChatmarkData")
}

fn existing_workspace(path: &str) -> Result<PathBuf, String> {
    let root = Path::new(path).canonicalize().map_err(|_| {
        "Workspace folder is unavailable. Locate it again or remove it from the list.".to_string()
    })?;
    if !root.is_dir() {
        return Err("Workspace path is not a folder.".into());
    }
    if !archive_dir(&root).is_dir() || !assets_dir(&root).is_dir() {
        return Err(
            "This folder is not a Chatmark workspace. Use Create Workspace for a new folder."
                .into(),
        );
    }
    Ok(root)
}

fn defaults(app: &AppHandle) -> StoredSettings {
    let workspace_root = default_root(app).to_string_lossy().into_owned();
    StoredSettings {
        language: default_language(),
        workspace_root: workspace_root.clone(),
        workspace_roots: vec![workspace_root],
        default_provider: None,
        default_model: None,
        providers: vec![ProviderConnection {
            id: Uuid::new_v4().to_string(),
            name: "Ollama".into(),
            kind: ProviderKind::Ollama,
            base_url: "http://127.0.0.1:11434/v1".into(),
            api_key: String::new(),
            models: vec![],
            model_names: BTreeMap::new(),
            context_windows: BTreeMap::new(),
            default_model: None,
            headers: BTreeMap::new(),
            timeout_seconds: 120,
            thinking_modes: vec!["auto".into()],
            local: true,
        }],
        brave_search_key: String::new(),
        compact_prompt: DEFAULT_COMPACT_PROMPT.into(),
        keybindings: BTreeMap::new(),
        color_mode: default_color_mode(),
        day_theme: default_day_theme(),
        night_theme: default_night_theme(),
        ui_font: default_font(),
        reading_font: default_font(),
        sidebar_font_size: default_sidebar_font_size(),
        content_font_size: default_content_font_size(),
        content_width: default_content_width(),
    }
}

fn read(app: &AppHandle) -> Result<StoredSettings, String> {
    let path = settings_path(app)?;
    if !path.exists() {
        return Ok(defaults(app));
    }
    let mut settings: StoredSettings = serde_json::from_str(&fs::read_to_string(path).map_err(|e| e.to_string())?)
        .map_err(|e| e.to_string())?;
    crate::keybindings::upgrade_theme_bindings(&mut settings.keybindings);
    crate::keybindings::upgrade_composer_bindings(&mut settings.keybindings);
    Ok(settings)
}

fn write(app: &AppHandle, settings: &StoredSettings) -> Result<(), String> {
    let path = settings_path(app)?;
    let parent = path.parent().ok_or("Settings path has no parent.")?;
    let mut temporary = NamedTempFile::new_in(parent).map_err(|e| e.to_string())?;
    serde_json::to_writer_pretty(&mut temporary, settings).map_err(|e| e.to_string())?;
    temporary.write_all(b"\n").map_err(|e| e.to_string())?;
    temporary.flush().map_err(|e| e.to_string())?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        temporary
            .as_file()
            .set_permissions(fs::Permissions::from_mode(0o600))
            .map_err(|e| e.to_string())?;
    }
    temporary.persist(path).map_err(|e| e.error.to_string())?;
    Ok(())
}

fn view(settings: &StoredSettings) -> SettingsView {
    let mut workspace_roots = settings.workspace_roots.clone();
    if !workspace_roots.contains(&settings.workspace_root) {
        workspace_roots.push(settings.workspace_root.clone());
    }
    workspace_roots.sort();
    workspace_roots.dedup();
    SettingsView {
        language: settings.language.clone(),
        workspace_root: settings.workspace_root.clone(),
        workspace_roots,
        default_provider: settings.default_provider.clone(),
        default_model: settings.default_model.clone(),
        providers: settings.providers.iter().map(ProviderView::from).collect(),
        has_brave_search_key: !settings.brave_search_key.is_empty(),
        brave_search_key_hint: brave_key_hint(&settings.brave_search_key),
        compact_prompt: effective_compact_prompt(&settings.compact_prompt).into(),
        keybindings: settings.keybindings.clone(),
        color_mode: settings.color_mode.clone(),
        day_theme: settings.day_theme.clone(),
        night_theme: settings.night_theme.clone(),
        ui_font: settings.ui_font.clone(),
        reading_font: settings.reading_font.clone(),
        sidebar_font_size: settings.sidebar_font_size,
        content_font_size: settings.content_font_size,
        content_width: settings.content_width,
    }
}

fn brave_key_hint(key: &str) -> Option<String> {
    if key.is_empty() { return None; }
    let suffix: String = key.chars().rev().take(4).collect::<String>().chars().rev().collect();
    if key.chars().count() < 8 || !suffix.chars().all(|character| character.is_ascii_alphanumeric()) {
        return Some("••••".into());
    }
    Some(format!("••••{suffix}"))
}

pub(crate) fn initialize(app: &AppHandle) -> Result<PathBuf, String> {
    let settings = read(app)?;
    let root = PathBuf::from(&settings.workspace_root);
    if !settings_path(app)?.exists() {
        // A denied/default location must still leave the workspace picker usable.
        let _ = prepare_startup_workspace(&root, true);
        write(app, &settings)?;
    } else {
        prepare_startup_workspace(&root, false)?;
    }
    Ok(root)
}

fn prepare_startup_workspace(root: &Path, first_run: bool) -> Result<(), String> {
    if first_run {
        fs::create_dir_all(root).map_err(|error| error.to_string())?;
        ensure_layout(root)?;
    }
    Ok(())
}

pub(crate) fn provider(app: &AppHandle, id: &str) -> Result<ProviderConnection, String> {
    read(app)?
        .providers
        .into_iter()
        .find(|provider| provider.id == id)
        .ok_or("Provider connection not found.".into())
}

pub(crate) fn ollama_connections(app: &AppHandle) -> Result<Vec<ProviderConnection>, String> {
    Ok(read(app)?
        .providers
        .into_iter()
        .filter(|connection| matches!(connection.kind, ProviderKind::Ollama))
        .collect())
}

pub(crate) fn compact_prompt(app: &AppHandle) -> Result<String, String> {
    let prompt = read(app)?.compact_prompt;
    Ok(effective_compact_prompt(&prompt).into())
}

fn effective_compact_prompt(prompt: &str) -> &str {
    if prompt.trim().is_empty() || prompt.trim() == LEGACY_COMPACT_PROMPT {
        DEFAULT_COMPACT_PROMPT
    } else {
        prompt
    }
}

pub(crate) fn brave_search_key(app: &AppHandle) -> Result<String, String> {
    Ok(read(app)?.brave_search_key)
}

pub(crate) fn background_workspaces(path: &Path) -> Result<Vec<PathBuf>, String> {
    let settings: StoredSettings = serde_json::from_str(&fs::read_to_string(path).map_err(|e| e.to_string())?).map_err(|e| e.to_string())?;
    let mut roots = settings.workspace_roots;
    roots.push(settings.workspace_root);
    roots.retain(|root| !root.trim().is_empty());
    roots.sort();
    roots.dedup();
    Ok(roots.into_iter().map(PathBuf::from).collect())
}

pub(crate) fn background_connection(path: &Path, id: &str) -> Result<(ProviderConnection, String), String> {
    let contents = fs::read_to_string(path).map_err(|error| format!("Cannot read application settings: {error}"))?;
    let settings: StoredSettings = serde_json::from_str(&contents).map_err(|_| "Application settings are invalid.".to_string())?;
    let connection = settings.providers.into_iter().find(|connection| connection.id == id)
        .ok_or("The task's provider connection no longer exists.")?;
    Ok((connection, settings.brave_search_key))
}

#[tauri::command]
pub(crate) fn get_settings(app: AppHandle) -> Result<SettingsView, String> {
    read(&app).map(|settings| view(&settings))
}

#[tauri::command]
pub(crate) fn set_default_model(
    provider_id: String,
    model: String,
    pinned: bool,
    app: AppHandle,
    writes: State<SettingsWriteState>,
) -> Result<SettingsView, String> {
    let _guard = writes
        .0
        .lock()
        .map_err(|_| "Settings lock is unavailable.")?;
    let mut settings = read(&app)?;
    let provider = settings
        .providers
        .iter()
        .find(|provider| provider.id == provider_id)
        .ok_or("Provider connection not found.")?;
    if !provider.models.contains(&model)
        && provider.default_model.as_deref() != Some(model.as_str())
    {
        return Err("Model is not available in this provider connection.".into());
    }
    if pinned {
        settings.default_provider = Some(provider_id);
        settings.default_model = Some(model);
    } else if settings.default_provider.as_deref() == Some(provider_id.as_str())
        && settings.default_model.as_deref() == Some(model.as_str())
    {
        settings.default_provider = None;
        settings.default_model = None;
    }
    write(&app, &settings)?;
    Ok(view(&settings))
}

#[tauri::command]
pub(crate) fn export_settings(directory: String, app: AppHandle) -> Result<String, String> {
    let settings = read(&app)?;
    write_settings_export(Path::new(&directory), &settings)
        .map(|path| path.to_string_lossy().into_owned())
}

fn write_settings_export(directory: &Path, settings: &StoredSettings) -> Result<PathBuf, String> {
    if !directory.is_dir() {
        return Err("Choose an existing export folder.".into());
    }
    let path = directory.join("chatmark-settings.json");
    let mut exported = view(settings);
    exported.brave_search_key_hint = None;
    for provider in &mut exported.providers {
        provider.headers.clear();
    }
    let contents = serde_json::to_string_pretty(&exported).map_err(|e| e.to_string())?;
    let mut temporary = NamedTempFile::new_in(directory).map_err(|e| e.to_string())?;
    temporary
        .write_all(contents.as_bytes())
        .map_err(|e| e.to_string())?;
    temporary.write_all(b"\n").map_err(|e| e.to_string())?;
    temporary.flush().map_err(|e| e.to_string())?;
    temporary.persist(&path).map_err(|e| e.error.to_string())?;
    Ok(path)
}

#[tauri::command]
pub(crate) fn save_settings(
    input: SettingsInput,
    app: AppHandle,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
    writes: State<SettingsWriteState>,
) -> Result<SettingsView, String> {
    let _guard = writes
        .0
        .lock()
        .map_err(|_| "Settings lock is unavailable.")?;
    crate::keybindings::validate(&input.keybindings)?;
    let previous = read(&app)?;
    let root = settings_workspace(&input.workspace_root, &previous.workspace_root)?;
    let providers: Vec<_> = input
        .providers
        .into_iter()
        .map(|value| {
            let id = value.id.unwrap_or_else(|| Uuid::new_v4().to_string());
            let chatgpt = matches!(value.kind, ProviderKind::Chatgpt);
            let selected_models = value.models;
            let model_names = value
                .model_names
                .into_iter()
                .filter(|(id, name)| selected_models.contains(id) && !name.trim().is_empty())
                .collect();
            let old_key = previous
                .providers
                .iter()
                .find(|provider| provider.id == id)
                .map(|provider| provider.api_key.clone())
                .unwrap_or_default();
            ProviderConnection {
                id,
                name: value.name,
                kind: value.kind,
                base_url: if chatgpt {"https://api.openai.com/v1".into()} else {value.base_url},
                api_key: if chatgpt || value.remove_api_key {
                    String::new()
                } else {
                    value
                        .api_key
                        .filter(|key| !key.is_empty())
                        .unwrap_or(old_key)
                },
                models: selected_models,
                model_names,
                context_windows: value
                    .context_windows
                    .into_iter()
                    .filter(|(_, limit)| *limit > 0)
                    .collect(),
                default_model: value.default_model,
                headers: if chatgpt {BTreeMap::new()} else {value.headers},
                timeout_seconds: value.timeout_seconds.max(1),
                thinking_modes: value.thinking_modes,
                local: !chatgpt && value.local,
            }
        })
        .collect();
    let (default_provider, default_model) = match (
        input.default_provider.filter(|value| !value.is_empty()),
        input.default_model.filter(|value| !value.is_empty()),
    ) {
        (Some(provider), Some(model))
            if providers.iter().any(|value| {
                value.id == provider
                    && (value.models.contains(&model)
                        || value.default_model.as_deref() == Some(model.as_str()))
            }) =>
        {
            (Some(provider), Some(model))
        }
        _ => (None, None),
    };
    let settings = StoredSettings {
        language: allowed(input.language, &["system", "en", "ru"], "system"),
        workspace_root: root.to_string_lossy().into_owned(),
        workspace_roots: {
            let mut roots = input.workspace_roots;
            let active = root.to_string_lossy().into_owned();
            if !active.is_empty() && !roots.contains(&active) {
                roots.push(active);
            }
            roots.sort();
            roots.dedup();
            roots
        },
        default_provider,
        default_model,
        providers,
        brave_search_key: if input.remove_brave_search_key {
            String::new()
        } else {
            input.brave_search_key.filter(|key| !key.is_empty()).unwrap_or(previous.brave_search_key.clone())
        },
        keybindings: input.keybindings,
        compact_prompt: if input.compact_prompt.trim().is_empty() {
            DEFAULT_COMPACT_PROMPT.into()
        } else {
            input.compact_prompt
        },
        color_mode: allowed(input.color_mode, &["system", "light", "dark"], "system"),
        day_theme: allowed(
            input.day_theme,
            &[
                "solarized",
                "gruvbox",
                "catppuccin",
                "ayu",
                "nord",
                "mariana",
            ],
            "ayu",
        ),
        night_theme: allowed(
            input.night_theme,
            &[
                "solarized",
                "gruvbox",
                "catppuccin",
                "ayu",
                "nord",
                "mariana",
            ],
            "mariana",
        ),
        ui_font: allowed(
            input.ui_font,
            &["system", "humanist", "serif", "mono"],
            "system",
        ),
        reading_font: allowed(
            input.reading_font,
            &["system", "humanist", "serif", "mono"],
            "system",
        ),
        sidebar_font_size: input.sidebar_font_size.clamp(11, 21),
        content_font_size: input.content_font_size.clamp(13, 26),
        content_width: input.content_width.clamp(560, 1400),
    };
    let workspace_changed = previous.workspace_root != settings.workspace_root;
    write(&app, &settings)?;
    state.set_root(root)?;
    if workspace_changed {
        crate::crypto::lock_all(&unlocks)?;
    }
    if workspace_changed || previous.workspace_roots != settings.workspace_roots {
        crate::tasks::sync_scheduler(&app)?;
    }
    Ok(view(&settings))
}

#[tauri::command]
pub(crate) fn switch_workspace(
    path: String,
    app: AppHandle,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
    writes: State<SettingsWriteState>,
) -> Result<SettingsView, String> {
    let _guard = writes
        .0
        .lock()
        .map_err(|_| "Settings lock is unavailable.")?;
    let mut settings = read(&app)?;
    let root = existing_workspace(&path)?;
    let root_string = root.to_string_lossy().into_owned();
    settings.workspace_root = root_string.clone();
    if !settings.workspace_roots.contains(&root_string) {
        settings.workspace_roots.push(root_string);
    }
    settings.workspace_roots.sort();
    settings.workspace_roots.dedup();
    write(&app, &settings)?;
    state.set_root(root)?;
    crate::crypto::lock_all(&unlocks)?;
    crate::tasks::sync_scheduler(&app)?;
    Ok(view(&settings))
}

#[tauri::command]
pub(crate) fn create_workspace(
    parent: String,
    name: String,
    app: AppHandle,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
    writes: State<SettingsWriteState>,
) -> Result<SettingsView, String> {
    let name = name.trim();
    if name.is_empty() || name == "." || name == ".." || name.contains('/') || name.contains('\\') {
        return Err("Enter a folder name without path separators.".into());
    }
    let parent = Path::new(&parent)
        .canonicalize()
        .map_err(|e| e.to_string())?;
    if !parent.is_dir() {
        return Err("Choose an existing parent folder.".into());
    }
    let root = parent.join(name);
    fs::create_dir(&root).map_err(|e| format!("Could not create workspace folder: {e}"))?;
    ensure_layout(&root)?;
    switch_workspace(
        root.to_string_lossy().into_owned(),
        app,
        state,
        unlocks,
        writes,
    )
}

#[tauri::command]
pub(crate) fn forget_workspace(
    path: String,
    app: AppHandle,
    writes: State<SettingsWriteState>,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<SettingsView, String> {
    let _guard = writes
        .0
        .lock()
        .map_err(|_| "Settings lock is unavailable.")?;
    let mut settings = read(&app)?;
    let detached = forget_saved_workspace(&mut settings, &path)?;
    write(&app, &settings)?;
    if detached {
        state.set_root(PathBuf::new())?;
        crate::crypto::lock_all(&unlocks)?;
    }
    crate::tasks::sync_scheduler(&app)?;
    Ok(view(&settings))
}

fn forget_saved_workspace(settings: &mut StoredSettings, path: &str) -> Result<bool, String> {
    let active = path == settings.workspace_root;
    if active && existing_workspace(path).is_ok() {
        return Err("Switch to another workspace before removing this one from the list.".into());
    }
    if !settings.workspace_roots.iter().any(|root| root == path) { return Err("Workspace is not in the saved list.".into()); }
    settings.workspace_roots.retain(|root| root != path);
    if active {settings.workspace_root.clear();}
    Ok(active)
}

#[tauri::command]
pub(crate) fn workspace_status(path: String) -> Result<bool, String> {
    Ok(existing_workspace(&path).is_ok())
}

fn settings_workspace(requested: &str, previous: &str) -> Result<PathBuf, String> {
    if requested == previous { Ok(PathBuf::from(requested)) }
    else { existing_workspace(requested) }
}

#[cfg(test)]
mod tests {
    #[test]
    fn native_go_settings_preserve_the_rust_schema() {
        let data = include_str!("../../internal/settings/testdata/native-settings.json");
        let settings: super::StoredSettings = serde_json::from_str(data).unwrap();
        assert_eq!(settings.language, "ru");
        assert_eq!(settings.color_mode, "dark");
        assert_eq!(settings.night_theme, "nord");
        assert_eq!(settings.default_provider.as_deref(), Some("native-provider"));
        assert_eq!(settings.providers[0].api_key, "fixture-key");
        assert_eq!(settings.providers[0].context_windows["model"], 8192);
        assert_eq!(settings.providers[0].model_names["model"], "Friendly");
        assert_eq!(settings.compact_prompt, "Keep original prompt");
        assert_eq!(settings.brave_search_key, "fixture-search-key");
    }

    #[test]
    fn language_defaults_for_existing_settings_and_survives_exports() {
        let mut settings: StoredSettings = serde_json::from_value(serde_json::json!({"workspace_root":"/test/workspace"})).unwrap();
        assert_eq!(settings.language,"system");
        settings.language="ru".into();
        let saved=serde_json::to_string(&settings).unwrap();
        let loaded:StoredSettings=serde_json::from_str(&saved).unwrap();
        assert_eq!(view(&loaded).language,"ru");
        let folder=tempfile::tempdir().unwrap();
        let path=write_settings_export(folder.path(),&loaded).unwrap();
        let exported:serde_json::Value=serde_json::from_str(&fs::read_to_string(path).unwrap()).unwrap();
        assert_eq!(exported["language"],"ru");
        assert_eq!(allowed("unsupported".into(),&["system","en","ru"],"system"),"system");
    }
    #[test]
    fn keybindings_default_for_older_settings_and_survive_serialization() {
        let mut settings: super::StoredSettings = serde_json::from_value(serde_json::json!({"workspace_root":"/test/workspace"})).unwrap();
        assert!(settings.keybindings.is_empty());
        settings.keybindings.insert("chatmark.search".into(), "CmdOrCtrl+L".into());
        settings.keybindings.insert("chatmark.new-conversation".into(), "".into());
        let saved = serde_json::to_string(&settings).unwrap();
        let loaded: super::StoredSettings = serde_json::from_str(&saved).unwrap();
        assert_eq!(super::view(&loaded).keybindings, settings.keybindings);
    }

    #[test]
    fn upgrades_only_the_old_default_compact_prompt() {
        assert_eq!(super::effective_compact_prompt(super::LEGACY_COMPACT_PROMPT), super::DEFAULT_COMPACT_PROMPT);
        assert_eq!(super::effective_compact_prompt(""), super::DEFAULT_COMPACT_PROMPT);
        assert_eq!(super::effective_compact_prompt("Keep my custom outline"), "Keep my custom outline");
    }
    use super::*;

    #[test]
    fn forgetting_the_last_unavailable_workspace_leaves_no_active_root() {
        let directory = tempfile::tempdir().unwrap();
        let missing = directory.path().join("missing").to_string_lossy().into_owned();
        let mut settings: StoredSettings = serde_json::from_value(serde_json::json!({"workspace_root":missing,"workspace_roots":[missing]})).unwrap();
        assert!(forget_saved_workspace(&mut settings, &missing).unwrap());
        assert!(settings.workspace_root.is_empty());
        assert!(settings.workspace_roots.is_empty());
        assert!(!Path::new(&missing).exists());
        assert!(forget_saved_workspace(&mut settings, "/unlisted").is_err());
        ensure_layout(directory.path()).unwrap();
        settings.workspace_root = directory.path().to_string_lossy().into_owned();
        settings.workspace_roots = vec![settings.workspace_root.clone()];
        let healthy = settings.workspace_root.clone();
        assert!(forget_saved_workspace(&mut settings, &healthy).is_err());
        assert_eq!(settings.workspace_root, healthy);
    }

    #[test]
    fn missing_saved_workspaces_do_not_prevent_startup_or_get_recreated() {
        let directory = tempfile::tempdir().unwrap();
        let missing = directory.path().join("removed");
        prepare_startup_workspace(&missing, false).unwrap();
        assert!(!missing.exists());
        assert!(!workspace_status(missing.to_string_lossy().into_owned()).unwrap());
        assert_eq!(settings_workspace(missing.to_str().unwrap(), missing.to_str().unwrap()).unwrap(), missing);
        assert!(settings_workspace(missing.to_str().unwrap(), "/other").is_err());
        assert_eq!(settings_workspace("", "").unwrap(), PathBuf::new());
        prepare_startup_workspace(&missing, true).unwrap();
        assert!(workspace_status(missing.to_string_lossy().into_owned()).unwrap());
    }

    #[test]
    fn opening_workspace_does_not_create_missing_directories() {
        let parent = tempfile::tempdir().unwrap();
        let absent = parent.path().join("absent");
        assert!(existing_workspace(absent.to_str().unwrap()).is_err());
        assert!(!absent.exists());
        let unrelated = parent.path().join("unrelated");
        fs::create_dir(&unrelated).unwrap();
        assert!(existing_workspace(unrelated.to_str().unwrap()).is_err());
        crate::conversations::ensure_layout(&unrelated).unwrap();
        assert_eq!(
            existing_workspace(unrelated.to_str().unwrap()).unwrap(),
            unrelated.canonicalize().unwrap()
        );

        let legacy = parent.path().join("legacy");
        fs::create_dir_all(legacy.join("chats")).unwrap();
        fs::create_dir(legacy.join("archive")).unwrap();
        assert!(existing_workspace(legacy.to_str().unwrap()).is_err());
        assert!(!legacy.join(".chatmark").exists());
    }

    #[test]
    fn exported_settings_file_omits_api_keys_and_all_custom_headers() {
        let settings: StoredSettings = serde_json::from_value(serde_json::json!({
            "workspace_root": "/test/workspace",
            "brave_search_key": "private-brave-key",
            "keybindings": {"chatmark.search":"CmdOrCtrl+L"},
            "providers": [{
                "id": "provider-1", "name": "Test", "kind": "ollama",
                "base_url": "http://localhost:11434/v1",
                "api_key": "private-api-key",
                "headers": {"Authorization": "Bearer private-header-token", "X-Custom": "private-custom-value"}
            }]
        })).unwrap();
        let directory = tempfile::tempdir().unwrap();
        let path = write_settings_export(directory.path(), &settings).unwrap();
        let contents = fs::read_to_string(path).unwrap();
        assert!(!contents.contains("private-api-key"));
        assert!(!contents.contains("private-header-token"));
        assert!(!contents.contains("private-custom-value"));
        assert!(!contents.contains("private-brave-key"));
        let exported: serde_json::Value = serde_json::from_str(&contents).unwrap();
        assert_eq!(exported["providers"][0]["headers"], serde_json::json!({}));
        assert_eq!(exported["providers"][0]["has_api_key"], true);
        assert_eq!(exported["has_brave_search_key"], true);
        assert!(exported.get("brave_search_key_hint").is_none());
        assert_eq!(exported["keybindings"]["chatmark.search"], "CmdOrCtrl+L");
    }

    #[test]
    fn brave_key_hint_reveals_only_a_safe_suffix() {
        assert_eq!(brave_key_hint(""), None);
        assert_eq!(brave_key_hint("short"), Some("••••".into()));
        assert_eq!(brave_key_hint("private-brave-key1234"), Some("••••1234".into()));
        assert_eq!(brave_key_hint("private-key\n!"), Some("••••".into()));
    }

    fn connection() -> ProviderConnection {
        ProviderConnection {
            id: "ollama".into(),
            name: "Local".into(),
            kind: ProviderKind::Ollama,
            base_url: "http://localhost:11434/v1".into(),
            api_key: "original-key".into(),
            models: vec!["old-model".into()],
            model_names: BTreeMap::new(),
            context_windows: BTreeMap::new(),
            default_model: Some("old-model".into()),
            headers: BTreeMap::new(),
            timeout_seconds: 120,
            thinking_modes: vec!["off".into()],
            local: true,
        }
    }

    #[test]
    fn old_provider_settings_without_model_names_still_load() {
        let mut value = serde_json::to_value(connection()).unwrap();
        value.as_object_mut().unwrap().remove("model_names");
        let restored: ProviderConnection = serde_json::from_value(value).unwrap();
        assert!(restored.model_names.is_empty());
    }

    #[test]
    fn appearance_choices_reject_unknown_values() {
        assert_eq!(allowed("nord".into(), &["ayu", "nord"], "ayu"), "nord");
        assert_eq!(allowed("unknown".into(), &["ayu", "nord"], "ayu"), "ayu");
        assert_eq!(42_u16.clamp(13, 26), 26);
    }
}
