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

use crate::{conversations::ensure_layout, state::WorkspaceState};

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
    providers: Vec<ProviderConnection>,
    #[serde(default = "default_compact_prompt")]
    compact_prompt: String,
}

fn default_compact_prompt() -> String {
    DEFAULT_COMPACT_PROMPT.into()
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
    pub providers: Vec<ProviderView>,
    pub compact_prompt: String,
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
    pub providers: Vec<ProviderInput>,
    pub compact_prompt: String,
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
    StoredSettings {
        workspace_root: default_root(app).to_string_lossy().into_owned(),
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
    SettingsView {
        workspace_root: settings.workspace_root.clone(),
        providers: settings.providers.iter().map(ProviderView::from).collect(),
        compact_prompt: settings.compact_prompt.clone(),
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
) -> Result<SettingsView, String> {
    let previous = read(&app)?;
    let root = Path::new(&input.workspace_root)
        .canonicalize()
        .unwrap_or_else(|_| PathBuf::from(&input.workspace_root));
    ensure_layout(&root)?;
    let providers = input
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
    let settings = StoredSettings {
        workspace_root: root.to_string_lossy().into_owned(),
        providers,
        compact_prompt: if input.compact_prompt.trim().is_empty() {
            DEFAULT_COMPACT_PROMPT.into()
        } else {
            input.compact_prompt
        },
    };
    write(&app, &settings)?;
    state.set_root(root)?;
    Ok(view(&settings))
}
