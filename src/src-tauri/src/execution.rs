use serde::Serialize;
use serde_json::Value;
use std::{path::PathBuf, sync::Arc};
use tauri::{AppHandle, Emitter, Manager};

type EventCallback = Arc<dyn Fn(&str, Value) + Send + Sync>;

pub(crate) struct ExecutionContext {
    pub python_folder: PathBuf,
    pub cache_folder: PathBuf,
    pub chatgpt_auth_folder: Option<PathBuf>,
    #[cfg(test)]
    pub chatgpt_test_transport: Option<(String, String)>,
    emitter: Option<EventCallback>,
}

impl ExecutionContext {
    pub(crate) fn desktop<R: tauri::Runtime>(app: &AppHandle<R>) -> Result<Self, String> {
        let handle = app.clone();
        Ok(Self {
            python_folder: app
                .path()
                .resolve("python-wasi", tauri::path::BaseDirectory::Resource)
                .map_err(|error| error.to_string())?,
            cache_folder: app
                .path()
                .app_cache_dir()
                .map_err(|error| error.to_string())?
                .join("python-wasm"),
            chatgpt_auth_folder: Some(
                app.path()
                    .app_config_dir()
                    .map_err(|error| error.to_string())?,
            ),
            #[cfg(test)]
            chatgpt_test_transport: None,
            emitter: Some(Arc::new(move |event, payload| {
                let _ = handle.emit(event, payload);
            })),
        })
    }

    #[cfg(test)]
    pub(crate) fn headless(python_folder: PathBuf, cache_folder: PathBuf) -> Self {
        Self {
            python_folder,
            cache_folder,
            chatgpt_auth_folder: None,
            chatgpt_test_transport: None,
            emitter: None,
        }
    }

    pub(crate) fn headless_with_events(
        python_folder: PathBuf,
        cache_folder: PathBuf,
        callback: impl Fn(&str, Value) + Send + Sync + 'static,
    ) -> Self {
        Self {
            python_folder,
            cache_folder,
            chatgpt_auth_folder: None,
            #[cfg(test)]
            chatgpt_test_transport: None,
            emitter: Some(Arc::new(callback)),
        }
    }

    pub(crate) fn emit<T: Serialize>(&self, event: &str, value: T) {
        if let Some(emitter) = &self.emitter {
            if let Ok(payload) = serde_json::to_value(value) {
                emitter(event, payload);
            }
        }
    }

    pub(crate) async fn run_python(&self, arguments: &Value) -> Result<String, String> {
        crate::python_tool::execute_in(
            arguments,
            self.python_folder.clone(),
            self.cache_folder.clone(),
        )
        .await
    }
}
