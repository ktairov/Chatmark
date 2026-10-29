use super::{atomic_write, task_dir};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::{fs, path::{Path, PathBuf}, sync::{Arc, Mutex}, time::{Duration, Instant}};

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub(crate) struct TaskProgress {
    pub run_id: String,
    pub content: String,
    pub reasoning: String,
    pub tools: Vec<Value>,
    #[serde(default)]
    pub generation_status: String,
    pub started_at: String,
    pub updated_at: String,
}
struct Snapshot { value: TaskProgress, flushed: Instant }
#[derive(Clone)]
pub(super) struct ProgressRecorder { root: PathBuf, path: PathBuf, snapshot: Arc<Mutex<Snapshot>> }

fn progress_path(root: &Path, id: &str, run_id: &str) -> Result<PathBuf, String> {
    if run_id.is_empty() || !run_id.chars().all(|c| c.is_ascii_alphanumeric() || c == '-') { return Err("Invalid run ID.".into()); }
    let folder = task_dir(root, id)?.join("progress");
    if fs::symlink_metadata(&folder).is_ok_and(|m| m.file_type().is_symlink()) { return Err("Progress folders cannot be symbolic links.".into()); }
    Ok(folder.join(format!("{run_id}.json")))
}
pub(super) fn read_progress(root: &Path, id: &str, run_id: &str) -> Result<Option<TaskProgress>, String> {
    let path = progress_path(root, id, run_id)?;
    if !path.exists() {return Ok(None);}
    if fs::symlink_metadata(&path).is_ok_and(|m| m.file_type().is_symlink()) {return Err("Progress files cannot be symbolic links.".into());}
    let value: TaskProgress = serde_json::from_str(&fs::read_to_string(path).map_err(|e|e.to_string())?).map_err(|e|e.to_string())?;
    if value.run_id != run_id {return Err("Progress belongs to a different run.".into());}
    Ok(Some(value))
}
fn runtime_folder(root:&Path,id:&str) -> Result<PathBuf,String> {
    let folder=task_dir(root,id)?.join("runtime");
    if fs::symlink_metadata(&folder).is_ok_and(|m|m.file_type().is_symlink()) {return Err("Runtime folders cannot be symbolic links.".into());}
    Ok(folder)
}
pub(super) fn write_active(root:&Path,id:&str,run:&super::TaskRun) -> Result<(),String> {
    let _=progress_path(root,id,&run.id)?;
    let folder=runtime_folder(root,id)?;fs::create_dir_all(&folder).map_err(|e|e.to_string())?;
    atomic_write(&folder.join(format!("{}.json",run.id)),&serde_json::to_string(run).map_err(|e|e.to_string())?)
}
pub(super) fn active_records(root:&Path,id:&str) -> Result<Vec<super::TaskRun>,String> {
    let folder=runtime_folder(root,id)?;if !folder.exists() {return Ok(vec![]);}
    let mut runs=vec![];
    for entry in fs::read_dir(folder).map_err(|e|e.to_string())? {
        let entry=entry.map_err(|e|e.to_string())?;
        if !entry.file_type().map_err(|e|e.to_string())?.is_file()||entry.path().extension().and_then(|v|v.to_str())!=Some("json") {continue;}
        let text=match fs::read_to_string(entry.path()) {Ok(text)=>text,Err(error) if error.kind()==std::io::ErrorKind::NotFound=>continue,Err(error)=>return Err(error.to_string())};
        let run:super::TaskRun=serde_json::from_str(&text).map_err(|e|e.to_string())?;
        if entry.path().file_stem().and_then(|v|v.to_str())!=Some(run.id.as_str()) {return Err("Runtime run ID does not match its filename.".into());}
        runs.push(run);
    }
    Ok(runs)
}
pub(super) fn cleanup_run(root:&Path,id:&str,run_id:&str) -> Result<(),String> {
    let paths=[runtime_folder(root,id)?.join(format!("{run_id}.json")),progress_path(root,id,run_id)?];
    for path in paths {match fs::remove_file(path) {Ok(())=>{},Err(error) if error.kind()==std::io::ErrorKind::NotFound=>{},Err(error)=>return Err(error.to_string())}}
    Ok(())
}
// Keep the lock inode stable while deleting only disposable execution state.
pub(super) fn cleanup_task(root: &Path, id: &str) -> Result<(), String> {
    let directory = task_dir(root, id)?;
    for name in ["runtime", "progress"] {
        let path = directory.join(name);
        match fs::symlink_metadata(&path) {
            Ok(metadata) if metadata.file_type().is_symlink() => return Err("Task runtime folders cannot be symbolic links.".into()),
            Ok(_) => fs::remove_dir_all(&path).map_err(|error| error.to_string())?,
            Err(error) if error.kind() == std::io::ErrorKind::NotFound => {},
            Err(error) => return Err(error.to_string()),
        }
    }
    match fs::remove_file(directory.join("stop.json")) {
        Ok(()) => Ok(()),
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => Ok(()),
        Err(error) => Err(error.to_string()),
    }
}
impl ProgressRecorder {
    pub(super) fn new(root: &Path, id: &str, run_id: &str) -> Result<Self,String> {
        let path = progress_path(root,id,run_id)?;
        fs::create_dir_all(path.parent().unwrap()).map_err(|e|e.to_string())?;
        let now = chrono::Utc::now().to_rfc3339();
        let recorder = Self {root:root.into(),path,snapshot:Arc::new(Mutex::new(Snapshot {value:TaskProgress {run_id:run_id.into(),content:String::new(),reasoning:String::new(),tools:vec![],generation_status:String::new(),started_at:now.clone(),updated_at:now},flushed:Instant::now()}))};
        recorder.flush()?;
        Ok(recorder)
    }
    pub(super) fn event(&self,event:&str,payload:Value) {
        let Ok(mut state) = self.snapshot.lock() else {return;};
        let first_text = state.value.content.is_empty() && state.value.reasoning.is_empty();
        let status_event = event == "generation-chunk" && payload["kind"] == "status";
        match event {
            "generation-chunk" => {
                let delta = payload["delta"].as_str().unwrap_or("");
                match payload["kind"].as_str() {
                    Some("content") => state.value.content.push_str(delta),
                    Some("content-reset") => state.value.content = delta.into(),
                    Some("reasoning") => state.value.reasoning.push_str(delta),
                    Some("status") => state.value.generation_status = delta.into(),
                    _ => return,
                }
            },
            "tool-activity" => {
                if let Some(index) = state.value.tools.iter().position(|tool|tool["call_id"] == payload["call_id"]) {state.value.tools[index] = payload;}
                else if state.value.tools.len() < 25 {state.value.tools.push(payload);}
            },
            _ => return,
        }
        state.value.updated_at = chrono::Utc::now().to_rfc3339();
        if first_text || event == "tool-activity" || status_event || state.flushed.elapsed() >= Duration::from_millis(250) {
            if let Ok(json) = serde_json::to_string(&state.value) {let _ = self.write(&json);}
            state.flushed = Instant::now();
        }
    }
    pub(super) fn flush(&self) -> Result<(),String> {
        let state = self.snapshot.lock().map_err(|_|"Task progress lock is unavailable.")?;
        self.write(&serde_json::to_string(&state.value).map_err(|e|e.to_string())?)
    }
    fn write(&self, value: &str) -> Result<(), String> {
        if !self.root.is_dir() || !self.path.parent().is_some_and(Path::is_dir) {
            return Err("Workspace or task progress folder is unavailable.".into());
        }
        atomic_write(&self.path, value)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn missing_workspace_is_not_recreated_by_progress_events() {
        let directory = tempfile::tempdir().unwrap();
        let root = directory.path().join("workspace");
        fs::create_dir(&root).unwrap();
        let recorder = ProgressRecorder::new(&root, &uuid::Uuid::new_v4().to_string(), "run").unwrap();
        fs::remove_dir_all(&root).unwrap();
        recorder.event("generation-chunk", serde_json::json!({"kind":"content","delta":"Partial response"}));
        assert!(recorder.flush().unwrap_err().contains("unavailable"));
        assert!(!root.exists());
    }

    #[test]
    fn progress_preserves_partial_text_resets_and_tool_status_per_run() {
        let temp = tempfile::tempdir().unwrap();let id = uuid::Uuid::new_v4().to_string();
        let recorder = ProgressRecorder::new(temp.path(), &id, "run-one").unwrap();
        recorder.event("generation-chunk",serde_json::json!({"kind":"content","delta":"Old draft"}));
        recorder.event("generation-chunk",serde_json::json!({"kind":"content-reset","delta":"New draft"}));
        recorder.event("generation-chunk",serde_json::json!({"kind":"status","delta":"Restoring connection · 1/2"}));
        assert_eq!(read_progress(temp.path(), &id, "run-one").unwrap().unwrap().generation_status, "Restoring connection · 1/2");
        recorder.event("generation-chunk",serde_json::json!({"kind":"status","delta":""}));
        recorder.event("tool-activity",serde_json::json!({"call_id":"call","status":"started"}));
        recorder.event("tool-activity",serde_json::json!({"call_id":"call","status":"completed","summary":"3 results"}));
        recorder.flush().unwrap();
        let progress = read_progress(temp.path(), &id, "run-one").unwrap().unwrap();
        assert_eq!(progress.content,"New draft");assert_eq!(progress.tools.len(),1);assert_eq!(progress.tools[0]["status"],"completed");
        assert!(read_progress(temp.path(), &id, "run-two").unwrap().is_none());
        assert!(read_progress(temp.path(), &id, "../outside").is_err());
    }
}
