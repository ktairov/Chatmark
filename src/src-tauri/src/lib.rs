use std::sync::atomic::Ordering;
use tauri::{Emitter, Manager, WindowEvent};
use tauri_plugin_window_state::{AppHandleExt, StateFlags};

mod attachments;
mod chatgpt_auth;
mod chatgpt_inference;
mod conversation_format;
mod conversations;
mod crypto;
mod menu;
mod keybindings;
mod memory;
mod providers;
mod openai_thinking_registry;
mod provider_catalog;
mod python_tool;
mod settings;
mod skills;
mod state;
mod execution;
mod runtime_context;
mod tasks;
mod tools;
#[cfg(test)]
mod test_support;

use attachments::{attach_file, attach_image, read_image_attachment};
use conversations::{
    append_message, compact_messages, create_conversation, create_conversation_folder,
    delete_conversation, delete_conversation_folder, delete_conversation_tag, export_conversation, export_article,
    fork_conversation, import_conversation, list_conversation_folders, list_conversations,
    load_conversation, move_conversation_folder, move_conversation_to_folder, rename_conversation,
    rename_conversation_folder, restore_compact, save_conversation, search_conversations,
    set_conversation_archived, set_conversation_pinned,
};
use crypto::{
    change_conversation_password, encrypt_conversation, lock_all_conversations, lock_conversation,
    remove_conversation_encryption, unlock_conversation, UnlockedChats,
};
use menu::build_app_menu;
use provider_catalog::{list_provider_models, preview_provider_models, refresh_ollama_models};
use providers::{
    compact_range, continue_reply, generate_reply, get_model_context, get_model_thinking_options,
    stop_generation, GenerationState,
};
use settings::{
    create_workspace, export_settings, forget_workspace, get_settings, save_settings,
    set_default_model, switch_workspace, workspace_status, SettingsWriteState,
};
use state::{LifecycleState, WorkspaceState};
use skills::{get_default_skills, list_skills, open_skills_folder, set_default_skills};

#[cfg(target_os = "macos")]
use tauri::RunEvent as MacRunEvent;

#[tauri::command]
fn hide_main_window(app: tauri::AppHandle) -> Result<(), String> {
    app.save_window_state(StateFlags::all())
        .map_err(|e| e.to_string())?;
    if let Some(window) = app.get_webview_window("main") {
        window.hide().map_err(|e| e.to_string())?
    }
    Ok(())
}

#[tauri::command]
fn exit_app(app: tauri::AppHandle, lifecycle: tauri::State<LifecycleState>) {
    lifecycle.allow_exit.store(true, Ordering::SeqCst);
    app.exit(0);
}

fn show(app: &tauri::AppHandle) {
    #[cfg(target_os = "macos")]
    let _ = app.show();
    if let Some(window) = app.get_webview_window("main") {
        let _ = window.unminimize();
        let _ = window.show();
        let _ = window.set_focus();
    }
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    tauri::Builder::default()
        .plugin(tauri_plugin_dialog::init())
        .manage(LifecycleState::default())
        .manage(GenerationState::default())
        .manage(SettingsWriteState::default())
        .manage(chatgpt_auth::AuthState::default())
        .manage(UnlockedChats::default())
        .plugin(tauri_plugin_opener::init())
        .plugin(tauri_plugin_window_state::Builder::default().build())
        .invoke_handler(tauri::generate_handler![
            chatgpt_auth::chatgpt_session,
            chatgpt_auth::chatgpt_sign_in,
            chatgpt_auth::chatgpt_cancel_sign_in,
            chatgpt_auth::chatgpt_refresh,
            chatgpt_auth::chatgpt_sign_out,
            chatgpt_inference::chatgpt_test_connection,
            conversations::resolve_conversation_path,
            memory::commands::list_memory,
            memory::commands::update_memory,
            memory::commands::remove_memory,
            memory::commands::open_memory_folder,
            menu::update_app_menu,
            menu::open_workspace_instructions,
            tasks::list_tasks,
            tasks::task_runs,
            tasks::task_progress,
            tasks::stop_task_run,
            tasks::mark_task_read,
            tasks::save_task,
            tasks::set_task_enabled,
            tasks::delete_task,
            tasks::run_task_now,
            get_settings,
            list_skills,
            open_skills_folder,
            get_default_skills,
            set_default_skills,
            save_settings,
            set_default_model,
            export_settings,
            list_conversations,
            list_conversation_folders,
            create_conversation_folder,
            rename_conversation_folder,
            delete_conversation_folder,
            delete_conversation_tag,
            move_conversation_to_folder,
            move_conversation_folder,
            rename_conversation,
            set_conversation_pinned,
            search_conversations,
            load_conversation,
            create_conversation,
            save_conversation,
            append_message,
            set_conversation_archived,
            delete_conversation,
            fork_conversation,
            compact_messages,
            restore_compact,
            attach_file,
            attach_image,
            read_image_attachment,
            import_conversation,
            export_conversation,
            export_article,
            generate_reply,
            continue_reply,
            stop_generation,
            compact_range,
            list_provider_models,
            get_model_context,
            get_model_thinking_options,
            preview_provider_models,
            refresh_ollama_models,
            encrypt_conversation,
            unlock_conversation,
            lock_conversation,
            lock_all_conversations,
            change_conversation_password,
            remove_conversation_encryption,
            switch_workspace,
            create_workspace,
            forget_workspace,
            workspace_status,
            hide_main_window,
            exit_app
        ])
        .on_window_event(|window, event| {
            if let WindowEvent::CloseRequested { api, .. } = event {
                api.prevent_close();
                let _ = window.emit("window-close-requested", ());
            }
        })
        .on_menu_event(|app, event| {
            let id = event.id().as_ref();
            if id.starts_with("chatmark.") {
                let _ = app.emit("app-menu", id.to_string());
            }
        })
        .setup(|app| {
            app.set_menu(build_app_menu(app.handle(), &menu::NativeMenuState::default())?)?;
            app.manage(menu::MenuSyncState::default());
            let root = settings::initialize(app.handle()).map_err(std::io::Error::other)?;
            app.manage(WorkspaceState::new(root));
            let scheduler_app = app.handle().clone();
            std::thread::spawn(move || {
                if let Err(error) = tasks::sync_scheduler(&scheduler_app) {
                    eprintln!("Scheduler registration: {error}");
                }
            });
            show(app.handle());
            Ok(())
        })
        .build(tauri::generate_context!())
        .expect("build failed")
        .run(|app, event| {
            if let tauri::RunEvent::ExitRequested { api, .. } = &event {
                let lifecycle = app.state::<LifecycleState>();
                if !lifecycle.allow_exit.load(Ordering::SeqCst) {
                    api.prevent_exit();
                    let _ = app.emit("app-exit-requested", ());
                }
            }
            #[cfg(target_os = "macos")]
            if let MacRunEvent::Reopen { .. } = event {
                show(app)
            }
            let _ = (&app, &event);
        });
}

pub fn run_cli(args: &[String]) -> Result<(), String> { tasks::cli(args) }
