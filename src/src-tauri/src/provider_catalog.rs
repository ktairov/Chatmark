use std::time::Duration;
use futures_util::future::join_all;
use reqwest::{header::{HeaderValue, AUTHORIZATION}, Client as HttpClient};
use serde::Serialize;
use serde_json::Value;
use tauri::AppHandle;

use crate::providers::{endpoint, headers};
use crate::settings::{ollama_connections, provider, ProviderConnection, ProviderInput, ProviderKind};

#[tauri::command]
pub(crate) async fn list_provider_models(
    provider_id: String,
    app: AppHandle,
) -> Result<Vec<String>, String> {
    let connection = provider(&app, &provider_id)?;
    if matches!(connection.kind, ProviderKind::Chatgpt) {
        return Ok(chatgpt_models(&app, &connection).await?.into_iter().map(|model| model.id).collect());
    }
    Ok(
        fetch_provider_models(&connection, Duration::from_secs(connection.timeout_seconds))
            .await?
            .into_iter()
            .map(|model| model.id)
            .collect(),
    )
}

#[tauri::command]
pub(crate) async fn preview_provider_models(
    input: ProviderInput,
    app: AppHandle,
) -> Result<Vec<ModelOption>, String> {
    if matches!(input.kind, ProviderKind::Chatgpt) {
        let id = input.id.as_deref().ok_or("Save the ChatGPT provider before loading models.")?;
        let connection = provider(&app, id)?;
        if !matches!(connection.kind, ProviderKind::Chatgpt) { return Err("Save the ChatGPT provider before loading models.".into()); }
        return chatgpt_models(&app, &connection).await;
    }
    let saved_key = input
        .id
        .as_deref()
        .and_then(|id| provider(&app, id).ok())
        .map(|connection| connection.api_key)
        .unwrap_or_default();
    let connection = ProviderConnection {
        id: input.id.unwrap_or_default(),
        name: input.name,
        kind: input.kind,
        base_url: input.base_url,
        api_key: if input.remove_api_key {
            String::new()
        } else {
            input
                .api_key
                .filter(|key| !key.is_empty())
                .unwrap_or(saved_key)
        },
        models: input.models,
        model_names: input.model_names,
        context_windows: input.context_windows,
        default_model: input.default_model,
        headers: input.headers,
        timeout_seconds: input.timeout_seconds,
        thinking_modes: input.thinking_modes,
        local: input.local,
    };
    if connection.base_url.trim().is_empty() {
        return Err("Set the provider Base URL before loading models.".into());
    }
    fetch_provider_models(
        &connection,
        Duration::from_secs(connection.timeout_seconds.clamp(1, 30)),
    )
    .await
}

#[derive(Serialize)]
pub(crate) struct ModelCatalog {
    provider_id: String,
    models: Vec<String>,
}

#[derive(Clone, Serialize)]
pub(crate) struct ModelOption {
    pub(crate) id: String,
    pub(crate) name: String,
}

#[tauri::command]
pub(crate) async fn refresh_ollama_models(app: AppHandle) -> Result<Vec<ModelCatalog>, String> {
    let connections = ollama_connections(&app)?;
    let results = join_all(connections.iter().map(|connection| {
        fetch_provider_models(
            connection,
            Duration::from_secs(connection.timeout_seconds.min(5)),
        )
    }))
    .await;
    let mut catalogs = Vec::new();
    for (connection, result) in connections.iter().zip(results) {
        let Ok(models) = result else { continue };
        let models: Vec<String> = models.into_iter().map(|model| model.id).collect();
        catalogs.push(ModelCatalog {
            provider_id: connection.id.clone(),
            models,
        });
    }
    Ok(catalogs)
}

async fn fetch_provider_models(
    connection: &ProviderConnection,
    timeout: Duration,
) -> Result<Vec<ModelOption>, String> {
    if matches!(connection.kind, ProviderKind::Chatgpt) {
        return Err("ChatGPT Plan model discovery is not enabled yet. Use Continue with ChatGPT to connect your account.".into());
    }
    let mut request_headers = headers(connection)?;
    let url = match connection.kind {
        ProviderKind::Anthropic => {
            request_headers.insert(
                "x-api-key",
                HeaderValue::from_str(&connection.api_key).map_err(|e| e.to_string())?,
            );
            request_headers.insert("anthropic-version", HeaderValue::from_static("2023-06-01"));
            endpoint(&connection.base_url, "models")
        }
        ProviderKind::Gemini => {
            request_headers.insert(
                "x-goog-api-key",
                HeaderValue::from_str(&connection.api_key).map_err(|e| e.to_string())?,
            );
            endpoint(&connection.base_url, "models")
        }
        _ => {
            if !connection.api_key.is_empty() {
                request_headers.insert(
                    AUTHORIZATION,
                    HeaderValue::from_str(&format!("Bearer {}", connection.api_key))
                        .map_err(|e| e.to_string())?,
                );
            }
            endpoint(&connection.base_url, "models")
        }
    };
    let response = HttpClient::builder()
        .timeout(timeout)
        .build()
        .map_err(|e| e.to_string())?
        .get(url)
        .headers(request_headers)
        .send()
        .await
        .map_err(|e| e.to_string())?;
    if !response.status().is_success() {
        return Err(format!("Could not list models: {}", response.status()));
    }
    let value: Value = response.json().await.map_err(|e| e.to_string())?;
    Ok(model_options_from_response(&connection.kind, &value))
}

pub(crate) fn model_options_from_response(kind: &ProviderKind, value: &Value) -> Vec<ModelOption> {
    let mut models: Vec<ModelOption> = match kind {
        ProviderKind::Chatgpt => value.get("models").and_then(Value::as_array).into_iter().flatten()
            .filter(|model| model["visibility"] == "list")
            .filter_map(|model| {
                let id = model["slug"].as_str()?.trim();
                if id.is_empty() { return None; }
                Some(ModelOption { id: id.into(), name: model["display_name"].as_str().map(str::trim).filter(|name| !name.is_empty()).unwrap_or(id).into() })
            }).collect(),
        ProviderKind::Gemini => value
            .get("models")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .filter_map(|model| {
                let name = model.get("name").and_then(Value::as_str)?;
                let id = name.trim_start_matches("models/").to_string();
                Some(ModelOption {
                    name: model.get("displayName").and_then(Value::as_str).map(str::trim).filter(|name| !name.is_empty()).unwrap_or(&id).to_string(),
                    id,
                })
            })
            .collect(),
        _ => value
            .get("data")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .filter_map(|model| {
                let id = model.get("id")?.as_str()?.to_string();
                let name = if matches!(kind, ProviderKind::Openrouter | ProviderKind::Anthropic) {
                    model
                        .get(if matches!(kind, ProviderKind::Anthropic) { "display_name" } else { "name" })
                        .and_then(Value::as_str)
                        .map(str::trim)
                        .filter(|name| !name.is_empty())
                        .unwrap_or(&id)
                        .to_string()
                } else {
                    id.clone()
                };
                Some(ModelOption { id, name })
            })
            .collect(),
    };
    if matches!(kind, ProviderKind::Chatgpt) {
        let mut seen = std::collections::HashSet::new();
        models.retain(|model| seen.insert(model.id.clone()));
        return models;
    }
    models.sort_by(|a, b| a.id.cmp(&b.id));
    models.dedup_by(|a, b| a.id == b.id);
    models
}

pub(crate) async fn chatgpt_models(app: &AppHandle, connection: &ProviderConnection) -> Result<Vec<ModelOption>, String> {
    let token = crate::chatgpt_auth::access_for_app(app, &connection.id).await?;
    let value = crate::chatgpt_inference::catalog(&token, Duration::from_secs(connection.timeout_seconds.clamp(1, 30))).await?;
    if !value["models"].is_array() { return Err("ChatGPT returned an invalid model catalog.".into()); }
    Ok(model_options_from_response(&ProviderKind::Chatgpt, &value))
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn chatgpt_catalog_preserves_server_order_and_uses_slugs_and_display_names() {
        let models = model_options_from_response(&ProviderKind::Chatgpt, &serde_json::json!({"models":[
            {"slug":"z-model","display_name":"Friendly Z","visibility":"list"},
            {"slug":"hidden","visibility":"hide"},{"slug":"a-model","visibility":"list"},
            {"slug":"z-model","display_name":"Duplicate","visibility":"list"},{"slug":"","visibility":"list"}
        ]}));
        assert_eq!(models.iter().map(|model| model.id.as_str()).collect::<Vec<_>>(), ["z-model", "a-model"]);
        assert_eq!(models[0].name, "Friendly Z");
        assert_eq!(models[1].name, "a-model");
    }
}
