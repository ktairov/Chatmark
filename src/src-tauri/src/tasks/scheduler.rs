//! One launchd service dispatches independent workers across saved workspaces.
use super::*;
#[cfg(target_os = "macos")]
mod native;

pub(super) const LABEL: &str = "com.chatmark.scheduler";

pub(super) fn path() -> Result<PathBuf, String> {
    Ok(std::env::home_dir()
        .ok_or("Home directory is unavailable.")?
        .join("Library/LaunchAgents")
        .join(format!("{LABEL}.plist")))
}

pub(super) fn plist(p: &LaunchPaths) -> String {
    let args = [
        p.exe.to_string_lossy().into_owned(),
        "scheduler-tick".into(),
        "--config".into(),
        p.config.to_string_lossy().into_owned(),
        "--resources".into(),
        p.resources.to_string_lossy().into_owned(),
        "--cache".into(),
        p.cache.to_string_lossy().into_owned(),
    ]
    .iter()
    .map(|arg| format!("<string>{}</string>", xml(arg)))
    .collect::<String>();
    format!("<?xml version=\"1.0\" encoding=\"UTF-8\"?><!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\"><plist version=\"1.0\"><dict><key>Label</key><string>{LABEL}</string><key>ProgramArguments</key><array>{args}</array><key>StartInterval</key><integer>60</integer><key>RunAtLoad</key><true/><key>AbandonProcessGroup</key><true/><key>ProcessType</key><string>Background</string><key>AssociatedBundleIdentifiers</key><array><string>com.chatmark.desktop</string></array></dict></plist>")
}

fn legacy_label(name: &str) -> Option<&str> {
    let label = name.strip_suffix(".plist")?;
    let rest = label.strip_prefix("com.chatmark.task.")?;
    let (hash, id) = rest.split_once('.')?;
    if hash.is_empty() || !hash.bytes().all(|byte| byte.is_ascii_hexdigit()) {
        return None;
    }
    uuid::Uuid::parse_str(id).ok()?;
    Some(label)
}

fn remove_legacy(
    folder: &Path,
    domain: &str,
    mut invoke: impl FnMut(&[String]) -> Result<(), String>,
) -> Result<(), String> {
    if !folder.is_dir() {
        return Ok(());
    }
    for entry in fs::read_dir(folder).map_err(|e| e.to_string())? {
        let entry = entry.map_err(|e| e.to_string())?;
        let name = entry.file_name();
        let Some(label) = name.to_str().and_then(legacy_label) else {
            continue;
        };
        if !entry.file_type().map_err(|e| e.to_string())?.is_file() {
            continue;
        }
        let service = format!("{domain}/{label}");
        if let Err(error) = invoke(&["bootout".into(), service.clone()]) {
            if invoke(&["print".into(), service]).is_ok() {
                return Err(error);
            }
        }
        fs::remove_file(entry.path()).map_err(|e| e.to_string())?;
    }
    Ok(())
}

pub(super) fn sync(p: &LaunchPaths) -> Result<(), String> {
    if !cfg!(target_os = "macos") {
        return Ok(());
    }
    let folder = p.config.parent().ok_or("Invalid settings path.")?;
    let registration_lock = OpenOptions::new()
        .create(true)
        .truncate(false)
        .read(true)
        .write(true)
        .open(folder.join("scheduler-registration.lock"))
        .map_err(|e| e.to_string())?;
    registration_lock.lock().map_err(|e| e.to_string())?;
    #[cfg(target_os = "macos")]
    if native::available(&p.exe) {
        return native::sync(p, needed(p)?);
    }
    reconcile(p, &path()?, &domain()?, launchctl)
}

fn needed(p: &LaunchPaths) -> Result<bool, String> {
    let roots = settings::background_workspaces(&p.config)?;
    // Missing drives must not disable schedules that will resume on reconnection.
    Ok(roots.iter().any(|root| {
        !root.is_dir()
            || repository::catalog(root)
                .map(|catalog| {
                    !catalog.errors.is_empty() || catalog.tasks.iter().any(|task| {
                        task.enabled
                            && crate::conversations::raw_for_id(root, &task.conversation_id)
                                .is_ok_and(|(_, meta, _)| !meta.archived)
                    })
                })
                .unwrap_or(true)
    }))
}

fn reconcile(
    p: &LaunchPaths,
    file: &Path,
    domain: &str,
    mut invoke: impl FnMut(&[String]) -> Result<(), String>,
) -> Result<(), String> {
    let needed = needed(p)?;
    let service = format!("{domain}/{LABEL}");
    let desired = needed.then(|| plist(p));
    #[cfg(target_os = "macos")]
    if needed && fs::read_to_string(file).ok().as_deref() != desired.as_deref() {
        if let Err(error) = register_bundle(&p.exe) {
            eprintln!("Scheduler application association: {error}");
        }
    }
    sync_registration(
        file,
        domain,
        &service,
        desired.as_deref(),
        false,
        &mut invoke,
    )?;
    if !needed && file.exists() {
        invoke(&["disable".into(), service])?;
    }
    remove_legacy(
        file.parent()
            .ok_or("Invalid scheduler registration path.")?,
        domain,
        invoke,
    )?;
    registration::invalidate();
    Ok(())
}

pub(super) fn bundled_status() -> Option<bool> {
    #[cfg(target_os = "macos")]
    { std::env::current_exe().ok().and_then(|exe| native::status(&exe)) }
    #[cfg(not(target_os = "macos"))]
    { None }
}

#[cfg(target_os = "macos")]
fn register_bundle(exe: &Path) -> Result<(), String> {
    use std::{ffi::c_void, os::unix::ffi::OsStrExt};
    #[link(name = "CoreFoundation", kind = "framework")]
    unsafe extern "C" {
        fn CFURLCreateFromFileSystemRepresentation(
            allocator: *const c_void,
            bytes: *const u8,
            length: isize,
            is_directory: u8,
        ) -> *const c_void;
        fn CFRelease(value: *const c_void);
    }
    #[link(name = "CoreServices", kind = "framework")]
    unsafe extern "C" {
        fn LSRegisterURL(url: *const c_void, update: u8) -> i32;
    }
    let Some(bundle) = exe
        .ancestors()
        .find(|path| path.extension().is_some_and(|extension| extension == "app"))
    else {
        return Ok(());
    };
    let bytes = bundle.as_os_str().as_bytes();
    // The URL owns a copy of the filesystem bytes and is released after registration.
    unsafe {
        let url = CFURLCreateFromFileSystemRepresentation(
            std::ptr::null(),
            bytes.as_ptr(),
            bytes.len() as isize,
            1,
        );
        if url.is_null() {
            return Err("Cannot resolve the Chatmark application bundle.".into());
        }
        let status = LSRegisterURL(url, 1);
        CFRelease(url);
        if status != 0 {
            return Err(format!(
                "Cannot register the Chatmark application bundle ({status})."
            ));
        }
    }
    Ok(())
}

pub(super) fn slot_id(task: &ScheduledTask, slot: DateTime<Local>) -> String {
    if task.schedule.frequency == "interval" {
        format!(
            "interval-{}-{}",
            task.schedule.interval_minutes.unwrap_or(0),
            slot.timestamp()
        )
    } else {
        slot.format("%Y-%m-%d-%H%M").to_string()
    }
}

fn due_slot(
    root: &Path,
    task: &ScheduledTask,
    now: DateTime<Local>,
) -> Result<Option<DateTime<Local>>, String> {
    if !task.enabled
        || crate::conversations::raw_for_id(root, &task.conversation_id)?
            .1
            .archived
    {
        return Ok(None);
    }
    validate_schedule(&task.schedule)?;
    let slot = calendar(&task.schedule, now, false).ok_or("No schedule slot.")?;
    let activated = task.scheduled_after.as_deref().unwrap_or(&task.created_at);
    if DateTime::parse_from_rfc3339(activated).is_ok_and(|date| slot < date) {
        return Ok(None);
    }
    if run_history_for_task(root, task)?
        .iter()
        .any(|run| run.id == slot_id(task, slot))
    {
        return Ok(None);
    }
    Ok(Some(slot))
}

fn dispatch(
    p: &LaunchPaths,
    now: DateTime<Local>,
    mut spawn: impl FnMut(&Path, &ScheduledTask, DateTime<Local>) -> Result<(), String>,
) -> Result<(), String> {
    for root in settings::background_workspaces(&p.config)? {
        if !root.is_dir() {
            continue;
        }
        let tasks = match repository::definitions(&root) {
            Ok(tasks) => tasks,
            Err(error) => {
                eprintln!("Scheduler skipped {}: {error}", root.display());
                continue;
            }
        };
        for task in tasks {
            let result = due_slot(&root, &task, now).and_then(|slot| match slot {
                Some(slot) => spawn(&root, &task, slot),
                None => Ok(()),
            });
            if let Err(error) = result {
                eprintln!("Scheduler task {}: {error}", task.id);
            }
        }
    }
    Ok(())
}

pub(super) fn can_start() -> bool {
    #[cfg(target_os = "macos")]
    {
        unsafe extern "C" {
            fn chatmark_scheduler_readiness() -> i32;
        }
        // This also rejects unknown power/network states without consuming a slot.
        unsafe { chatmark_scheduler_readiness() == 1 }
    }
    #[cfg(not(target_os = "macos"))]
    { true }
}

fn dispatch_if_ready(
    p: &LaunchPaths,
    now: DateTime<Local>,
    ready: bool,
    spawn: impl FnMut(&Path, &ScheduledTask, DateTime<Local>) -> Result<(), String>,
) -> Result<(), String> {
    if !ready { return Ok(()); }
    dispatch(p, now, spawn)
}

pub(super) fn tick(p: &LaunchPaths) -> Result<(), String> {
    tick_if_ready(p, can_start())
}

fn tick_if_ready(p: &LaunchPaths, ready: bool) -> Result<(), String> {
    if !ready { return Ok(()); }
    let folder = p.config.parent().ok_or("Invalid settings path.")?;
    let lock = OpenOptions::new()
        .create(true)
        .truncate(false)
        .read(true)
        .write(true)
        .open(folder.join("scheduler.lock"))
        .map_err(|e| e.to_string())?;
    if lock.try_lock().is_err() {
        return Ok(());
    }
    dispatch_if_ready(p, Local::now(), ready, |root, task, slot| {
        let task_lock = run_lock(root, &task.id)?;
        if task_lock.try_lock().is_err() {
            return Ok(());
        }
        let mut command = Command::new(&p.exe);
        command
            .args(arguments(root, &task.id, p, true))
            .arg("--due-slot")
            .arg(slot.timestamp().to_string())
            .stdin(std::process::Stdio::null())
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null());
        #[cfg(unix)]
        {
            use std::os::unix::process::CommandExt;
            command.process_group(0);
        }
        // Release before spawn: the worker acquires this lock for its entire run.
        drop(task_lock);
        let mut child = command.spawn().map_err(|e| e.to_string())?;
        std::thread::spawn(move || {
            let _ = child.wait();
        });
        Ok(())
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn unavailable_wake_or_network_defers_without_consuming_a_slot() {
        let dir = tempfile::tempdir().unwrap();
        let root = dir.path().join("workspace");
        let (_, mut task) = super::super::tests::fixture(&root);
        task.created_at = "2020-01-01T00:00:00Z".into();
        task.schedule = Schedule {
            frequency: "interval".into(), time: String::new(), days: vec![], interval_minutes: Some(1),
        };
        write_task(&root, &task).unwrap();
        let path = crate::conversations::raw_for_id(&root, &task.conversation_id).unwrap().0;
        let original = fs::read(&path).unwrap();
        let p = LaunchPaths {
            exe: "unused".into(), config: dir.path().join("settings.json"),
            resources: "unused".into(), cache: "unused".into(),
        };
        fs::write(&p.config, serde_json::json!({"workspace_root":root}).to_string()).unwrap();
        let now = Local::now();
        let awake = now + Duration::minutes(5);
        for time in [now, awake] {
            dispatch_if_ready(&p, time, false, |_, _, _| panic!("No worker may start during deferral")).unwrap();
        }
        assert_eq!(fs::read(&path).unwrap(), original);
        assert!(run_history_for_task(&root, &task).unwrap().is_empty());
        let mut slots = Vec::new();
        dispatch_if_ready(&p, awake, true, |_, candidate, slot| {
            assert_eq!(candidate.id, task.id);
            slots.push(slot);
            Ok(())
        }).unwrap();
        assert_eq!(slots, vec![calendar(&task.schedule, awake, false).unwrap()]);
        assert_eq!(fs::read(path).unwrap(), original);
    }

    #[test]
    fn deferred_tick_does_not_even_open_scheduler_storage() {
        let p = LaunchPaths {
            exe: "unused".into(), config: PathBuf::new(),
            resources: "unused".into(), cache: "unused".into(),
        };
        tick_if_ready(&p, false).unwrap();
    }

    #[test]
    fn adding_an_existing_workspace_enables_its_tasks_without_resaving_them() {
        let dir = tempfile::tempdir().unwrap();
        let active = dir.path().join("active");
        fs::create_dir(&active).unwrap();
        let added = dir.path().join("added");
        let (_, mut task) = super::super::tests::fixture(&added);
        task.created_at = "2020-01-01T00:00:00Z".into();
        task.schedule = Schedule {
            frequency: "interval".into(),
            time: String::new(),
            days: vec![],
            interval_minutes: Some(1),
        };
        write_task(&added, &task).unwrap();
        let original = fs::read(
            crate::conversations::raw_for_id(&added, &task.conversation_id)
                .unwrap()
                .0,
        )
        .unwrap();
        let config = dir.path().join("settings.json");
        let p = LaunchPaths {
            exe: "/unused/chatmark".into(),
            config: config.clone(),
            resources: "unused".into(),
            cache: "unused".into(),
        };
        let agent = dir.path().join("LaunchAgents/com.chatmark.scheduler.plist");
        fs::write(
            &config,
            serde_json::json!({"workspace_root":active,"workspace_roots":[active]}).to_string(),
        )
        .unwrap();
        reconcile(&p, &agent, "gui/501", |_| {
            panic!("An empty workspace needs no agent")
        })
        .unwrap();
        assert!(!agent.exists());

        // Registration reads the updated saved list, including inactive workspaces.
        fs::write(
            &config,
            serde_json::json!({"workspace_root":active,"workspace_roots":[active,added]})
                .to_string(),
        )
        .unwrap();
        let mut commands = vec![];
        reconcile(&p, &agent, "gui/501", |args| {
            commands.push(args.to_vec());
            Ok(())
        })
        .unwrap();
        assert!(commands.iter().any(|args| args[0] == "enable"));
        assert!(commands.iter().any(|args| args[0] == "bootstrap"));
        assert!(agent.exists());
        let now = Local::now();
        let mut dispatched = vec![];
        dispatch(&p, now, |root, task, slot| {
            dispatched.push((root.to_path_buf(), task.id.clone(), slot));
            Ok(())
        })
        .unwrap();
        assert_eq!(
            dispatched,
            vec![(
                added.clone(),
                task.id.clone(),
                calendar(&task.schedule, now, false).unwrap()
            )]
        );
        assert_eq!(
            fs::read(
                crate::conversations::raw_for_id(&added, &task.conversation_id)
                    .unwrap()
                    .0
            )
            .unwrap(),
            original
        );

        // A previously disabled but loaded shared agent is enabled without reinstallation.
        commands.clear();
        reconcile(&p, &agent, "gui/501", |args| {
            commands.push(args.to_vec());
            Ok(())
        })
        .unwrap();
        assert_eq!(
            commands
                .iter()
                .map(|args| args[0].as_str())
                .collect::<Vec<_>>(),
            vec!["print", "enable"]
        );
        task.enabled = false;
        write_task(&added, &task).unwrap();
        dispatch(&p, now, |_, _, _| {
            panic!("Paused tasks must remain paused after adding a workspace")
        })
        .unwrap();
    }

    #[test]
    fn migration_only_removes_owned_legacy_agents() {
        let folder = tempfile::tempdir().unwrap();
        let owned = format!("com.chatmark.task.a123.{}.plist", uuid::Uuid::new_v4());
        for name in [
            &owned,
            "com.chatmark.scheduler.plist",
            "com.other.task.plist",
            "com.chatmark.task.invalid.plist",
        ] {
            fs::write(folder.path().join(name), "test").unwrap();
        }
        let mut calls = vec![];
        remove_legacy(folder.path(), "gui/501", |args| {
            calls.push(args.to_vec());
            Ok(())
        })
        .unwrap();
        assert!(!folder.path().join(owned).exists());
        assert!(folder.path().join("com.chatmark.scheduler.plist").exists());
        assert!(folder.path().join("com.other.task.plist").exists());
        assert!(folder
            .path()
            .join("com.chatmark.task.invalid.plist")
            .exists());
        assert_eq!(calls.len(), 1);
    }

    #[test]
    fn dispatcher_skips_unavailable_roots_and_deduplicates_finished_slots() {
        let dir = tempfile::tempdir().unwrap();
        let root = dir.path().join("workspace");
        fs::create_dir(&root).unwrap();
        let (_, mut task) = super::super::tests::fixture(&root);
        task.created_at = "2020-01-01T00:00:00Z".into();
        task.schedule = Schedule {
            frequency: "interval".into(),
            time: String::new(),
            days: vec![],
            interval_minutes: Some(1),
        };
        write_task(&root, &task).unwrap();
        let other_root = dir.path().join("other-workspace");
        let (_, mut other_task) = super::super::tests::fixture(&other_root);
        other_task.created_at = task.created_at.clone();
        other_task.schedule = task.schedule.clone();
        write_task(&other_root, &other_task).unwrap();
        let config = dir.path().join("settings.json");
        fs::write(&config, serde_json::json!({"workspace_root":root,"workspace_roots":[dir.path().join("missing"),root,other_root]}).to_string()).unwrap();
        let p = LaunchPaths {
            exe: "unused".into(),
            config,
            resources: "unused".into(),
            cache: "unused".into(),
        };
        let now = Local::now();
        let mut selected = vec![];
        dispatch(&p, now, |root, task, slot| {
            selected.push((root.to_path_buf(), task.clone(), slot));
            Ok(())
        })
        .unwrap();
        assert_eq!(selected.len(), 2);
        for (root, task, slot) in selected {
            write_run(
                &root,
                &task,
                &TaskRun {
                    id: slot_id(&task, slot),
                    started_at: now.to_rfc3339(),
                    finished_at: Some(now.to_rfc3339()),
                    status: "completed".into(),
                    error: None,
                    progress: None,
                },
            )
            .unwrap();
        }
        dispatch(&p, now, |_, _, _| {
            panic!("A completed slot must not run again")
        })
        .unwrap();
        task.scheduled_after = Some((now + Duration::minutes(1)).to_rfc3339());
        assert!(due_slot(&root, &task, now).unwrap().is_none());
    }

    #[tokio::test]
    async fn worker_rejects_a_slot_invalidated_by_a_schedule_edit_without_contacting_a_provider() {
        let dir = tempfile::tempdir().unwrap();
        let (_, mut task) = super::super::tests::fixture(dir.path());
        task.created_at = "2020-01-01T00:00:00Z".into();
        task.schedule = Schedule {
            frequency: "interval".into(),
            time: String::new(),
            days: vec![],
            interval_minutes: Some(1),
        };
        task.scheduled_after = Some(Local::now().to_rfc3339());
        write_task(dir.path(), &task).unwrap();
        let p = LaunchPaths {
            exe: "unused".into(),
            config: dir.path().join("missing-settings"),
            resources: "unused".into(),
            cache: "unused".into(),
        };
        let obsolete =
            calendar(&task.schedule, Local::now() - Duration::minutes(1), false).unwrap();
        let error = execute_for_slot(dir.path(), &task.id, true, &p, Some(obsolete))
            .await
            .unwrap_err();
        assert!(error.contains("schedule changed"));
        assert!(load_from_root(dir.path(), &task.conversation_id)
            .unwrap()
            .messages
            .is_empty());
    }

    #[cfg(unix)]
    #[test]
    fn tick_returns_while_workers_run_in_separate_process_groups() {
        use std::os::unix::fs::PermissionsExt;
        let dir = tempfile::tempdir().unwrap();
        let root = dir.path().join("workspace");
        let (_, mut task) = super::super::tests::fixture(&root);
        task.created_at = "2020-01-01T00:00:00Z".into();
        task.schedule = Schedule {
            frequency: "interval".into(),
            time: String::new(),
            days: vec![],
            interval_minutes: Some(1),
        };
        write_task(&root, &task).unwrap();
        let exe = dir.path().join("worker.sh");
        fs::write(&exe, "#!/bin/sh\nfolder=$(dirname \"$0\")\nprintf '%s\\n' \"$@\" > \"$folder/arguments\"\necho $$ > \"$folder/pid\"\ni=0\nwhile [ ! -f \"$folder/release\" ] && [ $i -lt 500 ]; do sleep 0.01; i=$((i+1)); done\necho finished > \"$folder/finished\"\n").unwrap();
        fs::set_permissions(&exe, fs::Permissions::from_mode(0o700)).unwrap();
        let config = dir.path().join("settings.json");
        fs::write(
            &config,
            serde_json::json!({"workspace_root":root}).to_string(),
        )
        .unwrap();
        let p = LaunchPaths {
            exe,
            config,
            resources: "unused".into(),
            cache: "unused".into(),
        };
        tick_if_ready(&p, true).unwrap();
        for _ in 0..200 {
            if dir.path().join("pid").exists() {
                break;
            }
            std::thread::sleep(std::time::Duration::from_millis(10));
        }
        let running = !dir.path().join("finished").exists();
        let pid = fs::read_to_string(dir.path().join("pid"))
            .unwrap()
            .trim()
            .parse::<i32>()
            .unwrap();
        // The child is deliberately blocked on the release file until after this check.
        let separate_group = unsafe { libc::getpgid(pid) == pid && pid != libc::getpgrp() };
        fs::write(dir.path().join("release"), "release").unwrap();
        assert!(running, "The dispatcher must not wait for generation");
        assert!(
            separate_group,
            "Workers must survive the dispatcher's process-group cleanup"
        );
        let args = fs::read_to_string(dir.path().join("arguments")).unwrap();
        assert!(args.contains("--due-slot\n"));
        assert!(args.contains(&task.id));
        for _ in 0..200 {
            if dir.path().join("finished").exists() {
                return;
            }
            std::thread::sleep(std::time::Duration::from_millis(10));
        }
        panic!("Worker did not finish after release");
    }
}
