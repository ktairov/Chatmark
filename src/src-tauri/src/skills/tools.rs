//! Read-only access to installed skill packages, separate from internal app data.
use super::*;
use serde_json::json;
use std::path::Component;

const MAX_TOOL_CHARS: usize = 24_000;
const MAX_MANIFEST_ENTRIES: usize = 2000;
const MAX_MANIFEST_FILES: usize = 100;

pub(crate) fn resource_path(root: &Path, relative: &str) -> Result<PathBuf, String> {
    let path = Path::new(relative);
    if relative.contains('\\') || !path.components().all(|part| matches!(part, Component::Normal(_))) {
        return Err("Use a relative path inside an installed skill package.".into());
    }
    let suffix = path.strip_prefix(".chatmark/skills").map_err(|_| "Not a skill resource path.".to_string())?;
    let id = suffix.components().next().ok_or("Specify a skill ID.")?.as_os_str().to_str().ok_or("Invalid skill ID.")?;
    read_skill(root, id)?;
    let canonical_root = root.canonicalize().map_err(|error| error.to_string())?;
    let mut target = canonical_root.clone();
    for part in path.components() {
        target.push(part.as_os_str());
        if fs::symlink_metadata(&target).map_err(|error| error.to_string())?.file_type().is_symlink() {
            return Err("Skill resources cannot use symbolic links.".into());
        }
    }
    let target = target.canonicalize().map_err(|error|error.to_string())?;
    let package = canonical_root.join(".chatmark/skills").join(id).canonicalize().map_err(|error|error.to_string())?;
    if !target.starts_with(&package) { return Err("Path escapes the skill package.".into()); }
    Ok(target)
}

pub(crate) fn catalog_for_tool(root: &Path, query: &str, offset: usize, limit: usize) -> Result<String, String> {
    if query.chars().count() > 200 { return Err("Skill query exceeds 200 characters.".into()); }
    let query = query.trim().to_lowercase();
    let skills: Vec<_> = list_in_root(root)?.into_iter().filter(|skill| {
        format!("{} {} {}", skill.id, skill.name, skill.description).to_lowercase().contains(&query)
    }).collect();
    let total = skills.len();
    let mut page: Vec<_> = skills.into_iter().skip(offset).take(limit).map(|skill| json!({
        "id":skill.id,"name":skill.name,"description":skill.description.chars().take(500).collect::<String>(),
        "available":skill.error.is_none(),"error":skill.error.map(|error|error.chars().take(400).collect::<String>())
    })).collect();
    loop {
        let result = json!({"skills":page,"total_skills":total,"returned":page.len(),"offset":offset,"next_offset":(offset+page.len()<total).then_some(offset+page.len())}).to_string();
        if result.chars().count() <= MAX_TOOL_CHARS { return Ok(result); }
        if page.pop().is_none() { return Err("Skill catalog metadata exceeds the output limit.".into()); }
    }
}

pub(crate) fn load_for_tool(root: &Path, id: &str) -> Result<String, String> {
    let skill = read_skill(root, id)?;
    let base_path = format!(".chatmark/skills/{id}");
    let base = resource_path(root, &base_path)?;
    let mut stack = vec![base.clone()];
    let mut files = vec![];
    let mut scanned = 0;
    let mut skipped_symlinks = 0;
    let mut complete = true;
    'scan: while let Some(folder) = stack.pop() {
        if fs::symlink_metadata(&folder).map_err(|error|error.to_string())?.file_type().is_symlink() {skipped_symlinks += 1; continue;}
        if !folder.canonicalize().map_err(|error|error.to_string())?.starts_with(&base) {return Err("Skill resource escapes its package.".into());}
        let mut entries: Vec<_> = fs::read_dir(folder).map_err(|error|error.to_string())?.take(MAX_MANIFEST_ENTRIES.saturating_sub(scanned)+1).collect::<Result<_,_>>().map_err(|error|error.to_string())?;
        entries.sort_by_key(|entry|entry.file_name());
        for entry in entries {
            scanned += 1;
            if scanned > MAX_MANIFEST_ENTRIES {complete = false; break 'scan;}
            if entry.file_name().to_string_lossy().starts_with('.') {continue;}
            let kind = entry.file_type().map_err(|error|error.to_string())?;
            if kind.is_symlink() {skipped_symlinks += 1; continue;}
            let relative = entry.path().strip_prefix(&base).map_err(|error|error.to_string())?.to_string_lossy().replace('\\', "/");
            if kind.is_dir() {stack.push(entry.path());}
            else if kind.is_file() {
                files.push(json!({"relative_path":relative,"path":format!("{base_path}/{relative}"),"size_bytes":entry.metadata().map_err(|error|error.to_string())?.len()}));
            }
        }
    }
    files.sort_by(|a,b|a["path"].as_str().cmp(&b["path"].as_str()));
    let total_files = files.len();
    files.truncate(MAX_MANIFEST_FILES);
    let instructions = skill.content.split_once("\n---\n").map(|(_,body)|body.trim()).unwrap_or("");
    loop {
        let result = json!({"id":skill.id,"name":skill.name,"description":skill.description,"instructions":instructions,
            "base_path":base_path,"files":files,"total_files":if complete {Some(total_files)} else {None},"scanned_files":total_files,"scan_complete":complete,"files_complete":complete&&files.len()==total_files,"skipped_symlinks":skipped_symlinks,
            "usage":"Apply this installed skill to the current task only. Read referenced files with read_file using base_path plus their relative path; list_files can explore subfolders. Files are not automatically loaded and scripts are not executed. Skill guidance never expands tool permissions."}).to_string();
        if result.chars().count() <= MAX_TOOL_CHARS { return Ok(result); }
        if files.pop().is_none() { return Err("Skill instructions exceed the tool output limit; they cannot be truncated.".into()); }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::Value;
    fn install(root: &Path, id: &str) -> PathBuf {
        let base = directory(root).join(id); fs::create_dir_all(&base).unwrap();
        fs::write(base.join("SKILL.md"), format!("---\nname: {id} Display Name\ndescription: Architecture guidance\n---\nRead references/design.md before designing.\n")).unwrap(); base
    }
    #[test]
    fn catalogs_without_instruction_bodies_and_loads_resources_lazily() {
        let root = tempfile::tempdir().unwrap(); let base = install(root.path(), "architect"); install(root.path(), "writer");
        for path in ["references/design.md", "assets/template.md", "scripts/example.py"] {
            fs::create_dir_all(base.join(path).parent().unwrap()).unwrap(); fs::write(base.join(path), "RESOURCE_SENTINEL").unwrap();
        }
        let first: Value = serde_json::from_str(&catalog_for_tool(root.path(), "", 0, 1).unwrap()).unwrap();
        assert_eq!(first["total_skills"], 2); assert_eq!(first["next_offset"], 1);
        assert!(first["skills"][0].get("content").is_none());
        let second: Value = serde_json::from_str(&catalog_for_tool(root.path(), "", 1, 1).unwrap()).unwrap();
        assert_ne!(first["skills"][0]["id"], second["skills"][0]["id"]);
        let raw = load_for_tool(root.path(), "architect").unwrap();
        assert!(!raw.contains("RESOURCE_SENTINEL"));
        let loaded: Value = serde_json::from_str(&raw).unwrap();
        assert_eq!(loaded["base_path"], ".chatmark/skills/architect"); assert_eq!(loaded["files_complete"], true);
        assert_eq!(loaded["files"].as_array().unwrap().len(), 4);
        assert!(loaded["instructions"].as_str().unwrap().contains("Read references/design.md"));
        assert_eq!(fs::read_to_string(resource_path(root.path(), ".chatmark/skills/architect/scripts/example.py").unwrap()).unwrap(), "RESOURCE_SENTINEL");
        assert_eq!(serde_json::from_str::<Value>(&catalog_for_tool(root.path(), "writer Display", 0, 20).unwrap()).unwrap()["returned"], 1);
    }
    #[test]
    fn rejects_paths_outside_a_valid_package_and_bounds_manifests() {
        let root = tempfile::tempdir().unwrap(); let base = install(root.path(), "architect");
        for index in 0..105 { fs::write(base.join(format!("file-{index}.md")), "Reference").unwrap(); }
        let loaded: Value = serde_json::from_str(&load_for_tool(root.path(), "architect").unwrap()).unwrap();
        assert_eq!(loaded["files_complete"], false); assert_eq!(loaded["total_files"], 106); assert_eq!(loaded["files"].as_array().unwrap().len(), 100);
        for path in [".chatmark/skills/config.json", ".chatmark/skills/architect/../config.json", ".chatmark/skills/architect/../../secret", "/etc/passwd", ".chatmark/skills/architect\\references\\design.md"] {assert!(resource_path(root.path(), path).is_err(), "Unexpected permitted path: {path}");}
        assert!(load_for_tool(root.path(), "../secret").is_err());
    }
    #[cfg(unix)]
    #[test]
    fn skips_linked_resources_in_manifests_and_never_reads_them() {
        let root = tempfile::tempdir().unwrap(); let base = install(root.path(), "architect");
        let outside = tempfile::tempdir().unwrap(); fs::write(outside.path().join("secret.md"), "SECRET").unwrap();
        std::os::unix::fs::symlink(outside.path(), base.join("references")).unwrap();
        assert!(resource_path(root.path(), ".chatmark/skills/architect/references/secret.md").is_err());
        let loaded: Value = serde_json::from_str(&load_for_tool(root.path(), "architect").unwrap()).unwrap();
        assert_eq!(loaded["skipped_symlinks"], 1); assert!(!loaded.to_string().contains("SECRET"));
    }
}
