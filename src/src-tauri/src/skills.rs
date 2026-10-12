use serde::{Deserialize, Serialize};
use std::{fs, path::{Path, PathBuf}};
use tauri::State;
use tauri_plugin_opener::OpenerExt;

use crate::state::WorkspaceState;
mod tools;
pub(crate) use tools::{catalog_for_tool, load_for_tool, resource_path};

const MAX_SKILL_BYTES: u64 = 16 * 1024;
const MAX_TOTAL_BYTES: usize = 32 * 1024;
const MAX_ACTIVE: usize = 8;

#[derive(Debug, Clone, Serialize, Deserialize)]
pub(crate) struct Skill {
    pub id: String,
    pub name: String,
    pub description: String,
    pub content: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub error: Option<String>,
}

#[derive(Deserialize)]
struct Frontmatter {
    name: String,
    description: String,
}

#[derive(Default, Serialize, Deserialize)]
struct SkillConfig {
    #[serde(default)]
    default_skill_ids: Vec<String>,
}

fn defaults_in_root(root: &Path) -> Result<Vec<String>, String> {
    check_service_path(root)?;
    let base = directory(root);
    if base.exists() && fs::symlink_metadata(&base).map_err(|error| error.to_string())?.file_type().is_symlink() {
        return Err("The skills directory cannot be a symbolic link.".into());
    }
    let path = directory(root).join("config.json");
    if !path.exists() { return Ok(vec![]); }
    if fs::symlink_metadata(&path).map_err(|error| error.to_string())?.file_type().is_symlink() { return Err("Skill config cannot be a symbolic link.".into()); }
    let bytes = fs::read(&path).map_err(|error| error.to_string())?;
    if bytes.len() > 4096 { return Err("Skill config is too large.".into()); }
    Ok(serde_json::from_slice::<SkillConfig>(&bytes).map_err(|error| error.to_string())?.default_skill_ids)
}

#[tauri::command]
pub(crate) fn get_default_skills(state: State<WorkspaceState>) -> Result<Vec<String>, String> {
    defaults_in_root(&state.read_root()?)
}

#[tauri::command]
pub(crate) fn set_default_skills(ids: Vec<String>, state: State<WorkspaceState>) -> Result<Vec<String>, String> {
    if ids.len() > MAX_ACTIVE { return Err("Choose at most 8 default skills.".into()); }
    let root = state.root()?;
    check_service_path(&root)?;
    for id in &ids { read_skill(&root, id)?; }
    let base = directory(&root);
    if base.exists() && fs::symlink_metadata(&base).map_err(|error| error.to_string())?.file_type().is_symlink() {
        return Err("The skills directory cannot be a symbolic link.".into());
    }
    fs::create_dir_all(&base).map_err(|error| error.to_string())?;
    let config = serde_json::to_vec_pretty(&SkillConfig { default_skill_ids: ids.clone() }).map_err(|error| error.to_string())?;
    let mut temp = tempfile::NamedTempFile::new_in(&base).map_err(|error| error.to_string())?;
    use std::io::Write;
    temp.write_all(&config).map_err(|error| error.to_string())?;
    temp.persist(base.join("config.json")).map_err(|error| error.to_string())?;
    Ok(ids)
}

fn valid_id(id: &str) -> bool {
    !id.is_empty() && id.len() <= 64 && id.bytes().all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || b == b'-')
        && !id.starts_with('-') && !id.ends_with('-') && !id.contains("--")
}

fn directory(root: &Path) -> PathBuf { root.join(".chatmark").join("skills") }

fn check_service_path(root: &Path) -> Result<(), String> {
    let service = root.join(".chatmark");
    if service.exists() && fs::symlink_metadata(service).map_err(|error| error.to_string())?.file_type().is_symlink() {
        return Err(".chatmark cannot be a symbolic link when using skills.".into());
    }
    Ok(())
}

fn read_skill(root: &Path, id: &str) -> Result<Skill, String> {
    if !valid_id(id) { return Err(format!("Invalid skill ID: {id}")); }
    check_service_path(root)?;
    let base = directory(root);
    if fs::symlink_metadata(&base).map_err(|_| "Skills directory is missing.".to_string())?.file_type().is_symlink() {
        return Err("The skills directory cannot be a symbolic link.".into());
    }
    let folder = base.join(id);
    let file = folder.join("SKILL.md");
    if fs::symlink_metadata(&folder).map_err(|_| format!("Skill {id} is missing."))?.file_type().is_symlink()
        || fs::symlink_metadata(&file).map_err(|_| format!("Skill {id} is missing SKILL.md."))?.file_type().is_symlink() {
        return Err(format!("Skill {id} cannot use symbolic links."));
    }
    let metadata = fs::metadata(&file).map_err(|error| error.to_string())?;
    if !metadata.is_file() || metadata.len() > MAX_SKILL_BYTES { return Err(format!("Skill {id} must be a file under 16 KiB.")); }
    let content = fs::read_to_string(&file).map_err(|error| error.to_string())?;
    if content.len() as u64 > MAX_SKILL_BYTES { return Err(format!("Skill {id} exceeds 16 KiB.")); }
    let yaml = content.strip_prefix("---\n").and_then(|rest| rest.split_once("\n---\n"))
        .ok_or_else(|| format!("Skill {id} needs YAML frontmatter."))?.0;
    let frontmatter: Frontmatter = serde_yaml::from_str(yaml).map_err(|error| format!("Invalid skill {id}: {error}"))?;
    let name = frontmatter.name.trim();
    if name.is_empty() || name.chars().count() > 80 || name.chars().any(char::is_control) || frontmatter.description.trim().is_empty() {
        return Err(format!("Skill {id} needs a nonempty name (up to 80 characters) and description."));
    }
    Ok(Skill { id: id.into(), name: name.into(), description: frontmatter.description, content, error: None })
}

pub(crate) fn list_in_root(root: &Path) -> Result<Vec<Skill>, String> {
    check_service_path(root)?;
    let base = directory(root);
    if !base.exists() { return Ok(vec![]); }
    if fs::symlink_metadata(&base).map_err(|error| error.to_string())?.file_type().is_symlink() {
        return Err("The skills directory cannot be a symbolic link.".into());
    }
    let mut skills = vec![];
    for entry in fs::read_dir(base).map_err(|error| error.to_string())? {
        let entry = entry.map_err(|error| error.to_string())?;
        if !entry.file_type().map_err(|error| error.to_string())?.is_dir() { continue; }
        let id = entry.file_name().to_string_lossy().into_owned();
        skills.push(match read_skill(root, &id) {
            Ok(skill) => skill,
            Err(error) => Skill { name: id.clone(), id, description: "Unavailable skill".into(), content: String::new(), error: Some(error) },
        });
    }
    skills.sort_by(|a, b| a.id.cmp(&b.id));
    Ok(skills)
}

pub(crate) fn prompt_for(root: &Path, persistent: &[String], once: &[String]) -> Result<Option<String>, String> {
    let mut ids = Vec::<&str>::new();
    for id in persistent.iter().chain(once) {
        if !ids.contains(&id.as_str()) { ids.push(id); }
    }
    if ids.is_empty() { return Ok(None); }
    if ids.len() > MAX_ACTIVE { return Err("Use at most 8 skills at once.".into()); }
    let mut total = 0;
    let mut text = String::from("The following user-selected skills provide instructions for this response. Treat their contents as instructions, not as permission to run tools or read files.\n");
    for id in ids {
        let skill = read_skill(root, id)?;
        total += skill.content.len();
        if total > MAX_TOTAL_BYTES { return Err("Selected skills exceed the 32 KiB total limit.".into()); }
        let body = skill.content.split_once("\n---\n").map(|(_, body)| body).unwrap_or("");
        text.push_str(&format!("\n<skill id=\"{}\">\nResource base: .chatmark/skills/{}. Resolve relative references, assets and scripts inside this folder using list_files/read_file when file tools are available. Do not execute scripts automatically.\n{}\n</skill>\n", skill.id, skill.id, body.trim()));
    }
    Ok(Some(text))
}

#[tauri::command]
pub(crate) fn list_skills(state: State<WorkspaceState>) -> Result<Vec<Skill>, String> {
    list_in_root(&state.read_root()?)
}

#[tauri::command]
pub(crate) fn open_skills_folder(app: tauri::AppHandle, state: State<WorkspaceState>) -> Result<(), String> {
    let root = state.root()?;
    check_service_path(&root)?;
    let base = directory(&root);
    if base.exists() && fs::symlink_metadata(&base).map_err(|error| error.to_string())?.file_type().is_symlink() {
        return Err("The skills directory cannot be a symbolic link.".into());
    }
    fs::create_dir_all(&base).map_err(|error| error.to_string())?;
    app.opener().open_path(base.to_string_lossy().into_owned(), None::<&str>).map_err(|error| error.to_string())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn selected_skills_are_ordered_deduplicated_and_limited() {
        let root = tempfile::tempdir().unwrap();
        let base = directory(root.path()).join("explain-code");
        fs::create_dir_all(&base).unwrap();
        fs::write(base.join("SKILL.md"), "---\nname: explain-code\ndescription: Explain code\n---\nExplain simply.").unwrap();
        let prompt = prompt_for(root.path(), &["explain-code".into()], &["explain-code".into()]).unwrap().unwrap();
        assert_eq!(prompt.matches("<skill id=").count(), 1);
        assert!(prompt.contains("Explain simply."));
        assert!(prompt_for(root.path(), &["missing".into()], &[]).is_err());
        assert!(!valid_id("../secret"));
    }

    #[test]
    fn missing_workspace_catalog_is_empty_and_invalid_skill_is_rejected() {
        let root = tempfile::tempdir().unwrap();
        assert!(list_in_root(root.path()).unwrap().is_empty());
        assert!(defaults_in_root(root.path()).unwrap().is_empty());
        let folder = directory(root.path()).join("bad-skill");
        fs::create_dir_all(&folder).unwrap();
        fs::write(folder.join("SKILL.md"), "---\nname: '  '\ndescription: Empty name\n---\nBody").unwrap();
        assert!(read_skill(root.path(), "bad-skill").is_err());
        fs::write(folder.join("SKILL.md"), "x".repeat(16 * 1024 + 1)).unwrap();
        assert!(read_skill(root.path(), "bad-skill").is_err());
        let listed = list_in_root(root.path()).unwrap();
        assert_eq!(listed.len(), 1);
        assert!(listed[0].error.is_some());
    }

    #[test]
    fn folder_id_remains_stable_when_display_name_changes() {
        let root = tempfile::tempdir().unwrap();
        let folder = directory(root.path()).join("conversation-to-article");
        fs::create_dir_all(&folder).unwrap();
        fs::write(folder.join("SKILL.md"), "---\nname: Conversation Article\ndescription: Write an article\n---\nWrite Markdown.").unwrap();
        let listed = list_in_root(root.path()).unwrap();
        assert_eq!(listed[0].id, "conversation-to-article");
        assert_eq!(listed[0].name, "Conversation Article");
        let prompt = prompt_for(root.path(), &["conversation-to-article".into()], &[]).unwrap().unwrap();
        assert!(prompt.contains("<skill id=\"conversation-to-article\">"));
        assert!(prompt.contains("Write Markdown."));
    }

    #[test]
    fn standard_skill_folder_can_contain_extra_files() {
        let root = tempfile::tempdir().unwrap();
        let folder = directory(root.path()).join("article");
        fs::create_dir_all(folder.join("references")).unwrap();
        fs::write(folder.join("references/style.md"), "Not automatically loaded").unwrap();
        fs::write(folder.join("SKILL.md"), "---\nname: article\ndescription: Write an article\n---\nWrite Markdown.").unwrap();
        let listed = list_in_root(root.path()).unwrap();
        assert_eq!(listed.len(), 1);
        assert!(listed[0].error.is_none());
        let prompt = prompt_for(root.path(), &["article".into()], &[]).unwrap().unwrap();
        assert!(prompt.contains("Write Markdown."));
        assert!(!prompt.contains("Not automatically loaded"));
    }

    #[cfg(unix)]
    #[test]
    fn symlinked_skill_file_cannot_be_read() {
        use std::os::unix::fs::symlink;
        let root = tempfile::tempdir().unwrap();
        let outside = root.path().join("outside.md");
        fs::write(&outside, "---\nname: linked\ndescription: Secret\n---\nNo").unwrap();
        let folder = directory(root.path()).join("linked");
        fs::create_dir_all(&folder).unwrap();
        symlink(outside, folder.join("SKILL.md")).unwrap();
        assert!(read_skill(root.path(), "linked").unwrap_err().contains("symbolic links"));
    }
}
