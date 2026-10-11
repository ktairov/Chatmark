use super::{ScheduledTask, StoredTaskRun, TaskRun};
use crate::{conversation_format::render_frontmatter, conversations::{files, load_from_root, require_editable, save_loaded, tool_search_metadata}, crypto::UnlockedChats};
use std::{collections::HashSet, path::Path};

pub(super) fn definitions(root: &Path) -> Result<Vec<ScheduledTask>,String> {
    let mut tasks=vec![];let mut ids=HashSet::new();
    for path in files(root)? {
        let Some(meta)=tool_search_metadata(&path)? else {continue;};
        if meta.encrypted {continue;}
        for task in meta.tasks {
            uuid::Uuid::parse_str(&task.id).map_err(|_|"Invalid task ID in conversation metadata.")?;
            if task.conversation_id!=meta.id {return Err("Task owner does not match its conversation.".into());}
            if !ids.insert(task.id.clone()) {return Err("Duplicate task ID in workspace.".into());}
            tasks.push(task);
        }
    }
    Ok(tasks)
}
pub(super) fn read_task(root:&Path,id:&str) -> Result<ScheduledTask,String> {
    uuid::Uuid::parse_str(id).map_err(|_|"Invalid task ID.")?;
    definitions(root)?.into_iter().find(|task|task.id==id).ok_or_else(||"Task not found in conversation metadata.".into())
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
