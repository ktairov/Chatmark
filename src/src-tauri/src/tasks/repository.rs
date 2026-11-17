use super::{ScheduledTask, StoredTaskRun, TaskRun};
use crate::{conversation_format::render_frontmatter, conversations::{files, load_from_root, require_editable, save_loaded, tool_search_metadata}, crypto::UnlockedChats};
use std::{collections::{HashMap, HashSet}, path::{Path, PathBuf}, sync::{LazyLock, Mutex}};

const MAX_OWNER_HINTS: usize = 4096;
type OwnerKey = (PathBuf, String);
type Owner = (String, PathBuf);

// Hints contain no task settings or conversation content. Every hit rereads frontmatter.
#[derive(Default)]
struct OwnerHints(Mutex<HashMap<OwnerKey, Owner>>);
static OWNERS: LazyLock<OwnerHints> = LazyLock::new(OwnerHints::default);

impl OwnerHints {
    fn get(&self, root: &Path, id: &str) -> Option<Owner> {
        self.0.lock().ok()?.get(&(root.into(), id.into())).cloned()
    }

    fn forget(&self, root: &Path, id: &str) {
        if let Ok(mut entries) = self.0.lock() { entries.remove(&(root.into(), id.into())); }
    }

    fn replace_root(&self, root: &Path, owners: Vec<(String, Owner)>) {
        if let Ok(mut entries) = self.0.lock() {
            entries.retain(|(workspace, _), _| workspace != root);
            if entries.len() + owners.len() > MAX_OWNER_HINTS { entries.clear(); }
            entries.extend(owners.into_iter().take(MAX_OWNER_HINTS).map(|(id, owner)| ((root.into(), id), owner)));
        }
    }
}

pub(super) struct TaskCatalog {
    pub tasks: Vec<ScheduledTask>,
    pub errors: HashMap<String, String>,
}

pub(super) fn catalog(root: &Path) -> Result<TaskCatalog, String> {
    catalog_using(root, &OWNERS, files)
}

pub(super) fn definitions(root: &Path) -> Result<Vec<ScheduledTask>,String> {
    definitions_using(root, &OWNERS, files)
}

fn definitions_using(root: &Path, hints: &OwnerHints, scan: impl FnOnce(&Path) -> Result<Vec<PathBuf>, String>) -> Result<Vec<ScheduledTask>, String> {
    let catalog = catalog_using(root, hints, scan)?;
    Ok(catalog.tasks.into_iter().filter(|task| !catalog.errors.contains_key(&task.id)).collect())
}

fn catalog_using(root: &Path, hints: &OwnerHints, scan: impl FnOnce(&Path) -> Result<Vec<PathBuf>, String>) -> Result<TaskCatalog, String> {
    let mut tasks = Vec::new();
    let mut errors = HashMap::new();
    let mut ids = HashSet::new();
    let mut owners = Vec::new();
    for path in scan(root)? {
        let Some(meta) = tool_search_metadata(&path)? else {continue;};
        if meta.encrypted {continue;}
        for mut task in meta.tasks {
            if !ids.insert(task.id.clone()) {
                errors.insert(task.id.clone(), format!("Duplicate task ID in workspace, including {}. Fix the source metadata before running this task.", path.display()));
                continue;
            }
            let error = if uuid::Uuid::parse_str(&task.id).is_err() {
                Some("Invalid task ID in conversation metadata.".to_owned())
            } else if task.conversation_id != meta.id {
                // Keep the diagnostic linked to the actual owner, never the invalid destination.
                task.conversation_id = meta.id.clone();
                Some("Task owner does not match its conversation.".to_owned())
            } else {
                super::validate_schedule(&task.schedule).err()
            };
            task.conversation_id = meta.id.clone();
            if let Some(error) = error { errors.insert(task.id.clone(), format!("{error} Source: {}",path.display())); }
            owners.push((task.id.clone(), (meta.id.clone(), path.clone())));
            tasks.push(task);
        }
    }
    hints.replace_root(root, owners.into_iter().filter(|(id,_)|!errors.contains_key(id)).collect());
    Ok(TaskCatalog {tasks,errors})
}

// Revalidate the complete catalog at execution boundaries so a newly introduced
// duplicate cannot be hidden by a previously warmed owner hint.
pub(super) fn read_runnable_task(root: &Path, id: &str) -> Result<ScheduledTask, String> {
    let catalog = catalog(root)?;
    if let Some(error) = catalog.errors.get(id) {return Err(error.clone());}
    catalog.tasks.into_iter().find(|task|task.id==id).ok_or_else(||"Task not found in conversation metadata.".into())
}
pub(super) fn read_task(root:&Path,id:&str) -> Result<ScheduledTask,String> {
    read_task_using(root, id, &OWNERS, files)
}

fn read_task_using(root: &Path, id: &str, hints: &OwnerHints, scan: impl FnOnce(&Path) -> Result<Vec<PathBuf>, String>) -> Result<ScheduledTask, String> {
    uuid::Uuid::parse_str(id).map_err(|_|"Invalid task ID.")?;
    if let Some((owner, path)) = hints.get(root, id) {
        if crate::conversations::cached_path_is_regular(root, &path)? {
            if let Some(meta) = tool_search_metadata(&path)? {
                if !meta.encrypted && meta.id == owner {
                    let mut matches = meta.tasks.into_iter().filter(|task| task.id == id);
                    if let Some(task) = matches.next() {
                        if task.conversation_id != owner { return Err("Task owner does not match its conversation.".into()); }
                        if matches.next().is_some() { return Err("Duplicate task ID in conversation.".into()); }
                        return Ok(task);
                    }
                }
            }
        }
        hints.forget(root, id);
    }
    definitions_using(root, hints, scan)?.into_iter().find(|task|task.id==id).ok_or_else(||"Task not found in conversation metadata.".into())
}
// Mutation callers own the destination conversation lock for the whole read/write cycle.
pub(super) fn write_task(root:&Path,task:&ScheduledTask) -> Result<(),String> {
    if read_task(root,&task.id).is_ok_and(|existing|existing.conversation_id!=task.conversation_id) {return Err("Tasks cannot be moved between conversations.".into());}
    let mut chat=load_from_root(root,&task.conversation_id)?;require_editable(&chat.meta)?;
    if chat.meta.encrypted {return Err("Encrypted conversations cannot be scheduled.".into());}
    let mut task=task.clone();
    if let Some(old)=chat.meta.tasks.iter().find(|old|old.id==task.id) {task.seen_run_id=old.seen_run_id.clone();}
    chat.meta.tasks.retain(|old|old.id!=task.id);chat.meta.tasks.push(task);
    if render_frontmatter(&chat.meta)?.len()>4_000_000 {return Err("Task definitions exceed the conversation metadata limit.".into());}
    save_loaded(root,&chat,&UnlockedChats::default())
}
pub(super) fn remove_task(root:&Path,task:&ScheduledTask) -> Result<(),String> {
    let mut chat=load_from_root(root,&task.conversation_id)?;require_editable(&chat.meta)?;
    chat.meta.tasks.retain(|old|old.id!=task.id);
    save_loaded(root,&chat,&UnlockedChats::default())
}
pub(super) fn stored_runs(root:&Path,task:&ScheduledTask) -> Result<Vec<TaskRun>,String> {
    Ok(load_from_root(root,&task.conversation_id)?.task_runs.into_iter().filter(|entry|entry.task_id==task.id).map(|entry|entry.run).collect())
}
pub(super) fn persist_run(root:&Path,task:&ScheduledTask,run:&TaskRun) -> Result<(),String> {
    let mut chat=load_from_root(root,&task.conversation_id)?;require_editable(&chat.meta)?;
    chat.task_runs.retain(|entry|entry.task_id!=task.id||entry.run.id!=run.id);
    chat.task_runs.push(StoredTaskRun {task_id:task.id.clone(),run:run.clone()});
    save_loaded(root,&chat,&UnlockedChats::default())
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::{fs, time::Instant};

    #[test]
    fn invalid_and_duplicate_definitions_are_visible_but_do_not_block_healthy_tasks() {
        let directory = tempfile::tempdir().unwrap();let root=directory.path();
        let (_,healthy)=super::super::tests::fixture(root);
        let mut chat=load_from_root(root,&healthy.conversation_id).unwrap();
        let mut invalid=healthy.clone();invalid.id="invalid-id".into();
        chat.meta.tasks.push(invalid.clone());save_loaded(root,&chat,&UnlockedChats::default()).unwrap();
        let snapshot=catalog(root).unwrap();
        assert_eq!(snapshot.tasks.len(),2);assert!(snapshot.errors[&invalid.id].contains("Invalid task ID"));
        assert_eq!(definitions(root).unwrap(),vec![healthy.clone()]);
        invalid.id=uuid::Uuid::new_v4().to_string();
        chat.meta.tasks[1]=invalid.clone();save_loaded(root,&chat,&UnlockedChats::default()).unwrap();
        read_task(root,&invalid.id).unwrap();
        let mut duplicate=chat.clone();duplicate.meta.id=uuid::Uuid::new_v4().to_string();
        duplicate.meta.tasks=vec![invalid.clone()];duplicate.meta.tasks[0].conversation_id=duplicate.meta.id.clone();
        fs::write(root.join("duplicate.md"),crate::conversations::render(&duplicate).unwrap()).unwrap();
        let snapshot=catalog(root).unwrap();
        assert_eq!(snapshot.tasks.len(),2);assert!(snapshot.errors[&invalid.id].contains("Duplicate task ID"));
        assert_eq!(definitions(root).unwrap(),vec![healthy.clone()]);
        assert!(read_runnable_task(root,&invalid.id).unwrap_err().contains("Duplicate task ID"));
        assert_eq!(read_runnable_task(root,&healthy.id).unwrap(),healthy);
    }

    #[test]
    fn repeated_task_reads_use_fresh_owner_metadata_and_rescan_only_after_move_or_deletion() {
        let directory = tempfile::tempdir().unwrap();
        let root = directory.path();
        let (_, mut task) = super::super::tests::fixture(root);
        for number in 0..1000 { fs::write(root.join(format!("note-{number}.md")), "# An unrelated note\n").unwrap(); }
        let hints = OwnerHints::default();
        let cold = Instant::now();
        assert_eq!(read_task_using(root, &task.id, &hints, files).unwrap(), task);
        let cold_elapsed = cold.elapsed();
        task.prompt = "A freshly edited instruction".into();
        write_task(root, &task).unwrap();
        let warm = Instant::now();
        for _ in 0..100 {
            assert_eq!(read_task_using(root, &task.id, &hints, |_| panic!("Warm reads must not scan the workspace")).unwrap(), task);
        }
        eprintln!("Task lookup with 1,000 unrelated files: cold {:?}, 100 warm reads {:?}", cold_elapsed, warm.elapsed());
        let (_, old_path) = hints.get(root, &task.id).unwrap();
        let moved = root.join("renamed-conversation.md");
        fs::rename(&old_path, &moved).unwrap();
        let mut scans = 0;
        assert_eq!(read_task_using(root, &task.id, &hints, |root| { scans += 1; files(root) }).unwrap(), task);
        assert_eq!(scans, 1);
        assert_eq!(hints.get(root, &task.id).unwrap().1, moved);
        fs::remove_file(&moved).unwrap();
        assert!(read_task_using(root, &task.id, &hints, files).unwrap_err().contains("Task not found"));
        assert!(hints.get(root, &task.id).is_none());
    }

    #[cfg(unix)]
    #[test]
    fn owner_hints_are_workspace_scoped_and_reject_replaced_files_and_symlinks() {
        let directory = tempfile::tempdir().unwrap();
        let root = directory.path().join("workspace");
        let (_, task) = super::super::tests::fixture(&root);
        let hints = OwnerHints::default();
        read_task_using(&root, &task.id, &hints, files).unwrap();
        let (_, path) = hints.get(&root, &task.id).unwrap();
        let other_root = directory.path().join("other-workspace");
        fs::create_dir(&other_root).unwrap();
        assert!(read_task_using(&other_root, &task.id, &hints, files).is_err());
        let original = fs::read_to_string(&path).unwrap();
        fs::remove_file(&path).unwrap();
        let outside = directory.path().join("outside.md");
        fs::write(&outside, &original).unwrap();
        std::os::unix::fs::symlink(&outside, &path).unwrap();
        assert!(read_task_using(&root, &task.id, &hints, files).is_err());
        fs::remove_file(&path).unwrap();
        fs::write(&path, &original).unwrap();
        read_task_using(&root, &task.id, &hints, files).unwrap();
        let replacement = original.replace(&task.conversation_id, &uuid::Uuid::new_v4().to_string());
        fs::write(&path, &replacement).unwrap();
        let mut scanned = false;
        assert_eq!(read_task_using(&root, &task.id, &hints, |_| { scanned = true; Ok(vec![]) }).unwrap_err(), "Task not found in conversation metadata.");
        assert!(scanned, "A replaced conversation must invalidate its owner hint");
    }
}
