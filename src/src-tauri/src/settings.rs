use serde::{Deserialize, Serialize};
use std::{
    collections::BTreeMap,
    fs,
    io::Write,
    path::{Path, PathBuf},
};
use tauri::{AppHandle, Manager, State};
use tempfile::NamedTempFile;
use uuid::Uuid;

use crate::{conversations::ensure_layout, crypto::UnlockedChats, state::WorkspaceState};

pub(crate) const DEFAULT_COMPACT_PROMPT: &str = "Summarize the selected conversation range faithfully. Preserve decisions, constraints, unresolved questions, important facts, file paths, commands, and next steps. Remove repetition and conversational filler. Do not invent information.";

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub(crate) enum ProviderKind {
    Ollama,
    Openrouter,
    Openai,
    Anthropic,
    Gemini,
    OpenaiCompatible,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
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
    workspace_root: String,
    #[serde(default)]
    workspace_roots: Vec<String>,
    #[serde(default)]
    default_provider: Option<String>,
    #[serde(default)]
    default_model: Option<String>,
    #[serde(default)]
    providers: Vec<ProviderConnection>,
    #[serde(default = "default_compact_prompt")]
    compact_prompt: String,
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
    pub workspace_root: String,
    pub workspace_roots: Vec<String>,
    pub default_provider: Option<String>,
    pub default_model: Option<String>,
    pub providers: Vec<ProviderView>,
    pub compact_prompt: String,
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
    pub workspace_root: String,
    #[serde(default)]
    pub workspace_roots: Vec<String>,
    #[serde(default)]
    pub default_provider: Option<String>,
    #[serde(default)]
    pub default_model: Option<String>,
    pub providers: Vec<ProviderInput>,
    pub compact_prompt: String,
    pub color_mode: String,
    pub day_theme: String,
    pub night_theme: String,
    pub ui_font: String,
    pub reading_font: String,
    pub sidebar_font_size: u16,
    pub content_font_size: u16,
    pub content_width: u16,
}

fn settings_path(app: &AppHandle) -> Result<PathBuf, String> {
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

fn defaults(app: &AppHandle) -> StoredSettings {
    let workspace_root = default_root(app).to_string_lossy().into_owned();
    StoredSettings {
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
            default_model: None,
            headers: BTreeMap::new(),
            timeout_seconds: 120,
            thinking_modes: vec!["off".into(), "low".into(), "medium".into(), "high".into()],
            local: true,
        }],
        compact_prompt: DEFAULT_COMPACT_PROMPT.into(),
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
    serde_json::from_str(&fs::read_to_string(path).map_err(|e| e.to_string())?)
        .map_err(|e| e.to_string())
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
        workspace_root: settings.workspace_root.clone(),
        workspace_roots,
        default_provider: settings.default_provider.clone(),
        default_model: settings.default_model.clone(),
        providers: settings.providers.iter().map(ProviderView::from).collect(),
        compact_prompt: settings.compact_prompt.clone(),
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

pub(crate) fn initialize(app: &AppHandle) -> Result<PathBuf, String> {
    let settings = read(app)?;
    let root = PathBuf::from(&settings.workspace_root);
    ensure_layout(&root)?;
    if !settings_path(app)?.exists() {
        write(app, &settings)?;
    }
    Ok(root)
}

pub(crate) fn provider(app: &AppHandle, id: &str) -> Result<ProviderConnection, String> {
    read(app)?
        .providers
        .into_iter()
        .find(|provider| provider.id == id)
        .ok_or("Provider connection not found.".into())
}

pub(crate) fn compact_prompt(app: &AppHandle) -> Result<String, String> {
    Ok(read(app)?.compact_prompt)
}

#[tauri::command]
pub(crate) fn get_settings(app: AppHandle) -> Result<SettingsView, String> {
    read(&app).map(|settings| view(&settings))
}

#[tauri::command]
pub(crate) fn export_settings(directory: String, app: AppHandle) -> Result<String, String> {
    let directory = PathBuf::from(directory);
    if !directory.is_dir() {
        return Err("Choose an existing export folder.".into());
    }
    let path = directory.join("chatmark-settings.json");
    let contents = serde_json::to_string_pretty(&view(&read(&app)?)).map_err(|e| e.to_string())?;
    let mut temporary = NamedTempFile::new_in(&directory).map_err(|e| e.to_string())?;
    temporary
        .write_all(contents.as_bytes())
        .map_err(|e| e.to_string())?;
    temporary.write_all(b"\n").map_err(|e| e.to_string())?;
    temporary.flush().map_err(|e| e.to_string())?;
    temporary.persist(&path).map_err(|e| e.error.to_string())?;
    Ok(path.to_string_lossy().into_owned())
}

#[tauri::command]
pub(crate) fn save_settings(
    input: SettingsInput,
    app: AppHandle,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<SettingsView, String> {
    let previous = read(&app)?;
    let root = Path::new(&input.workspace_root)
        .canonicalize()
        .unwrap_or_else(|_| PathBuf::from(&input.workspace_root));
    ensure_layout(&root)?;
    let providers: Vec<_> = input
        .providers
        .into_iter()
        .map(|value| {
            let id = value.id.unwrap_or_else(|| Uuid::new_v4().to_string());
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
                base_url: value.base_url,
                api_key: if value.remove_api_key {
                    String::new()
                } else {
                    value
                        .api_key
                        .filter(|key| !key.is_empty())
                        .unwrap_or(old_key)
                },
                models: value.models,
                default_model: value.default_model,
                headers: value.headers,
                timeout_seconds: value.timeout_seconds.max(1),
                thinking_modes: value.thinking_modes,
                local: value.local,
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
        workspace_root: root.to_string_lossy().into_owned(),
        workspace_roots: {
            let mut roots = input.workspace_roots;
            let active = root.to_string_lossy().into_owned();
            if !roots.contains(&active) {
                roots.push(active);
            }
            roots.sort();
            roots.dedup();
            roots
        },
        default_provider,
        default_model,
        providers,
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
    Ok(view(&settings))
}

#[tauri::command]
pub(crate) fn switch_workspace(
    path: String,
    app: AppHandle,
    state: State<WorkspaceState>,
    unlocks: State<UnlockedChats>,
) -> Result<SettingsView, String> {
    let mut settings = read(&app)?;
    let root = Path::new(&path)
        .canonicalize()
        .unwrap_or_else(|_| PathBuf::from(&path));
    ensure_layout(&root)?;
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
    Ok(view(&settings))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn appearance_choices_reject_unknown_values() {
        assert_eq!(allowed("nord".into(), &["ayu", "nord"], "ayu"), "nord");
        assert_eq!(allowed("unknown".into(), &["ayu", "nord"], "ayu"), "ayu");
        assert_eq!(42_u16.clamp(13, 26), 26);
    }
}
