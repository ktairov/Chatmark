mod protocol;
mod storage;

use protocol::{Attempt, Identity, ISSUER, RESOURCE, TOKEN};
use reqwest::Client;
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::{collections::HashMap, sync::Mutex, time::Duration};
use tauri::{AppHandle, State};
use tauri_plugin_opener::OpenerExt;
use tokio::{
    io::{AsyncReadExt, AsyncWriteExt},
    net::TcpListener,
    sync::watch,
};
use zeroize::Zeroize;
use std::path::Path;

#[derive(Default)]
pub(crate) struct AuthState(Mutex<HashMap<String, watch::Sender<bool>>>);

#[derive(Clone, Serialize, Deserialize)]
struct Tokens {
    access: String,
    refresh: Option<String>,
    id_token: Option<String>,
    scopes: Vec<String>,
    expires_at: i64,
    earliest_refresh_at: Option<i64>,
}
impl Drop for Tokens {
    fn drop(&mut self) {
        self.access.zeroize();
        if let Some(value) = &mut self.refresh {
            value.zeroize();
        }
        if let Some(value) = &mut self.id_token {
            value.zeroize();
        }
    }
}

#[derive(Clone, Serialize, Deserialize)]
struct Registration {
    #[serde(default)]
    generation: String,
    identity: Option<Identity>,
    client_id: String,
    host_id: String,
    tokens: Option<Tokens>,
}

#[derive(Serialize)]
pub(crate) struct SessionView {
    registered: bool,
    signed_in: bool,
    plan_enabled: bool,
    expired: bool,
    email: Option<String>,
    expires_at: Option<i64>,
    earliest_refresh_at: Option<i64>,
    can_refresh: bool,
    warning: Option<String>,
}

fn view(registration: Option<&Registration>) -> SessionView {
    let tokens = registration.and_then(|registration| registration.tokens.as_ref());
    SessionView {
        registered: registration.is_some(),
        signed_in: tokens.is_some(),
        plan_enabled: tokens.is_some_and(|tokens| {
            tokens
                .scopes
                .iter()
                .any(|scope| scope == "chatgpt.tokens.use.direct")
        }),
        expired: tokens.is_some_and(|tokens| tokens.expires_at <= chrono::Utc::now().timestamp()),
        email: registration
            .and_then(|registration| registration.identity.as_ref())
            .and_then(|identity| identity.email.clone()),
        expires_at: tokens.map(|tokens| tokens.expires_at),
        earliest_refresh_at: tokens.and_then(|tokens| tokens.earliest_refresh_at),
        can_refresh: tokens.is_some_and(|tokens| tokens.refresh.is_some()),
        warning: None,
    }
}

fn check_provider(app: &AppHandle, id: &str) -> Result<(), String> {
    uuid::Uuid::parse_str(id).map_err(|_| "Invalid ChatGPT provider ID.".to_string())?;
    if !matches!(
        crate::settings::provider(app, id)?.kind,
        crate::settings::ProviderKind::Chatgpt
    ) {
        return Err("This connection is not a ChatGPT Plan provider.".into());
    }
    Ok(())
}

async fn load(directory: &Path, id: String) -> Result<Option<Registration>, String> {
    let lock = storage::lock_at(directory).await?;
    let directory = directory.to_path_buf();
    tokio::task::spawn_blocking(move || { let _lock = lock; storage::load(&directory, &id) })
        .await
        .map_err(|_| "Cannot read ChatGPT session.".to_string())?
}

async fn save(directory: &Path, id: String, registration: Registration) -> Result<(), String> {
    let lock = storage::lock_at(directory).await?;
    let directory = directory.to_path_buf();
    tokio::task::spawn_blocking(move || { let _lock = lock; storage::save(&directory, &id, &registration) })
        .await
        .map_err(|_| "Cannot save ChatGPT session.".to_string())?
}

async fn sign_in_snapshot(directory: &Path, id: &str) -> Result<(Option<Registration>, String), String> {
    let lock = storage::lock_at(directory).await?;
    let directory = directory.to_path_buf();
    let id = id.to_owned();
    tokio::task::spawn_blocking(move || {
        let _lock = lock;
        Ok((storage::load(&directory, &id)?, storage::host_id(&directory)?))
    }).await.map_err(|_| "Cannot prepare ChatGPT sign-in.".to_string())?
}

async fn commit_sign_in(directory: &Path, id: &str, expected: Option<&str>, registration: Registration) -> Result<(), String> {
    let _provider = storage::provider_lock(directory, id).await?;
    let lock = storage::lock_at(directory).await?;
    let directory = directory.to_path_buf();
    let id = id.to_owned();
    let expected = expected.map(str::to_owned);
    tokio::task::spawn_blocking(move || {
        let _lock = lock;
        let current = storage::load(&directory, &id)?;
        if current.as_ref().map(|account| account.generation.as_str()) != expected.as_deref() {
            return Err("ChatGPT account changed during sign-in. Start sign-in again.".into());
        }
        storage::save(&directory, &id, &registration)
    }).await.map_err(|_| "Cannot save ChatGPT sign-in.".to_string())?
}

fn client() -> Result<Client, String> {
    Client::builder()
        .redirect(reqwest::redirect::Policy::none())
        .timeout(Duration::from_secs(20))
        .build()
        .map_err(|_| "Cannot initialize ChatGPT authentication transport.".into())
}

async fn json(response: reqwest::Response) -> Result<Value, String> {
    if response
        .content_length()
        .is_some_and(|length| length > 1_048_576)
    {
        return Err("ChatGPT authentication response is too large.".into());
    }
    let bytes = zeroize::Zeroizing::new(
        response
            .bytes()
            .await
            .map_err(|_| "Cannot read ChatGPT authentication response.")?
            .to_vec(),
    );
    if bytes.len() > 1_048_576 {
        return Err("ChatGPT authentication response is too large.".into());
    }
    serde_json::from_slice(&bytes).map_err(|_| "Invalid ChatGPT authentication response.".into())
}

async fn discovery(client: &Client) -> Result<Value, String> {
    let response = client
        .get(format!("{ISSUER}/.well-known/openid-configuration"))
        .send()
        .await
        .map_err(|_| "Cannot reach OpenAI authentication discovery.".to_string())?;
    if !response.status().is_success() {
        return Err("OpenAI authentication discovery is unavailable.".into());
    }
    let value = json(response).await?;
    if value["issuer"] != ISSUER {
        return Err("OpenAI authentication issuer does not match.".into());
    }
    Ok(value)
}

async fn identity(
    client: &Client,
    token: &str,
    client_id: &str,
    nonce: Option<&str>,
    previous: Option<&Identity>,
) -> Result<Identity, String> {
    let discovery = discovery(client).await?;
    let url = protocol::trusted_endpoint(
        discovery["jwks_uri"]
            .as_str()
            .ok_or("OpenAI discovery has no JWKS endpoint.")?,
    )?;
    let response = client
        .get(url)
        .send()
        .await
        .map_err(|_| "Cannot load OpenAI token verification keys.")?;
    if !response.status().is_success() {
        return Err("OpenAI token verification keys are unavailable.".into());
    }
    let keys = serde_json::from_value(json(response).await?)
        .map_err(|_| "Invalid OpenAI verification keys.")?;
    protocol::validate_identity(token, &keys, client_id, nonce, previous)
}

fn token_set(value: &Value, previous: Option<&Tokens>) -> Result<Tokens, String> {
    if !value["token_type"]
        .as_str()
        .is_some_and(|value| value.eq_ignore_ascii_case("Bearer"))
    {
        return Err("ChatGPT did not return a Bearer token.".into());
    }
    let access = value["access_token"]
        .as_str()
        .filter(|value| !value.is_empty())
        .ok_or("ChatGPT did not return an access token.")?;
    let expires = value["expires_in"]
        .as_i64()
        .filter(|value| *value > 0)
        .ok_or("ChatGPT returned an invalid token lifetime.")?;
    let expires_at = chrono::Utc::now()
        .timestamp()
        .checked_add(expires)
        .ok_or("ChatGPT token expiry is invalid.")?;
    let scope = value["scope"]
        .as_str()
        .map(|value| value.split_whitespace().map(str::to_owned).collect())
        .unwrap_or_else(|| {
            previous
                .map(|tokens| tokens.scopes.clone())
                .unwrap_or_default()
        });
    let refresh = value["refresh_token"]
        .as_str()
        .filter(|value| !value.is_empty())
        .map(str::to_owned);
    if previous.is_some_and(|tokens| tokens.refresh.is_some()) && refresh.is_none() {
        return Err(
            "ChatGPT refresh did not return a replacement refresh token. Reconnect the account."
                .into(),
        );
    }
    let earliest_refresh_at = value["earliest_refresh_at"].as_i64().or_else(|| {
        value["earliest_refresh_at"]
            .as_str()
            .and_then(|value| chrono::DateTime::parse_from_rfc3339(value).ok())
            .map(|value| value.timestamp())
    });
    Ok(Tokens {
        access: access.into(),
        refresh,
        id_token: value["id_token"]
            .as_str()
            .map(str::to_owned)
            .or_else(|| previous.and_then(|tokens| tokens.id_token.clone())),
        scopes: scope,
        expires_at,
        earliest_refresh_at,
    })
}

async fn token_response(response: reqwest::Response) -> Result<Value, String> {
    if response.status().is_success() {
        return json(response).await;
    }
    let status = response.status();
    let value = json(response).await.unwrap_or_default();
    Err(token_error_message(status,&value))
}

fn token_error_code(value: &Value) -> &str {
    value["error"].as_str().or_else(||value.pointer("/error/code").and_then(Value::as_str))
        .filter(|value| {
            !value.is_empty() && value.len() <= 80
                && value
                    .bytes()
                    .all(|byte| byte.is_ascii_alphanumeric() || byte == b'_')
        })
        .unwrap_or("oauth_request_failed")
}

fn token_error_message(status: reqwest::StatusCode, value: &Value) -> String {
    let code=token_error_code(value);
    format!(
        "ChatGPT authorization failed ({status}, {code}). Reconnect if authorization has expired."
    )
}

fn unusable_refresh(status: reqwest::StatusCode, code: &str) -> bool {
    matches!(status.as_u16(),400|401|403) && matches!(code,
        "invalid_grant"|"invalid_refresh_token"|"token_expired"|"refresh_token_expired"|
        "refresh_token_invalidated"|"refresh_token_reused")
}

async fn callback(
    listener: TcpListener,
    attempt: &Attempt,
    stop: &mut watch::Receiver<bool>,
) -> Result<(String, String), String> {
    let authority = listener
        .local_addr()
        .map_err(|_| "Callback listener is unavailable.")?
        .to_string();
    let wait = async {
        loop {
            let (mut socket, peer) = listener
                .accept()
                .await
                .map_err(|_| "Cannot receive the ChatGPT callback.")?;
            if !peer.ip().is_loopback() {
                continue;
            }
            let mut request = Vec::new();
            let headers = async {
                while !request.ends_with(b"\r\n\r\n") {
                    if request.len() >= 16_384 {
                        return Err(());
                    }
                    let byte = socket.read_u8().await.map_err(|_| ())?;
                    request.push(byte);
                }
                Ok(())
            };
            if tokio::time::timeout(Duration::from_secs(3), headers).await != Ok(Ok(())) {
                continue;
            }
            let Ok(request) = String::from_utf8(request) else {
                continue;
            };
            let mut lines = request.lines();
            let mut first = lines.next().unwrap_or("").split_whitespace();
            let method = first.next();
            let target = first.next().unwrap_or("");
            let hosts: Vec<_> = lines
                .filter_map(|line| line.split_once(':'))
                .filter(|(key, _)| key.eq_ignore_ascii_case("host"))
                .collect();
            let valid = method == Some("GET")
                && hosts.len() == 1
                && hosts[0].1.trim() == authority
                && attempt.has_state(target);
            let result = if valid {
                attempt.callback(target)
            } else {
                Err("Invalid OAuth callback.")
            };
            let body = if valid {
                "Sign-in received. Return to Chatmark to see the result."
            } else {
                "Invalid callback. Return to Chatmark and try again."
            };
            let status = if valid { "200 OK" } else { "400 Bad Request" };
            let response = format!("HTTP/1.1 {status}\r\nContent-Type: text/plain; charset=utf-8\r\nCache-Control: no-store\r\nReferrer-Policy: no-referrer\r\nConnection: close\r\nContent-Length: {}\r\n\r\n{body}", body.len());
            let _ = tokio::time::timeout(
                Duration::from_secs(2),
                socket.write_all(response.as_bytes()),
            )
            .await;
            if valid {
                return result.map_err(str::to_owned);
            }
        }
    };
    tokio::select! {
        result = tokio::time::timeout(Duration::from_secs(300), wait) => result.map_err(|_| "ChatGPT sign-in timed out. Try again.".to_string())?,
        _ = stop.changed() => Err("ChatGPT sign-in was cancelled.".into()),
    }
}

#[tauri::command]
pub(crate) async fn chatgpt_session(
    provider_id: String,
    app: AppHandle,
) -> Result<SessionView, String> {
    check_provider(&app, &provider_id)?;
    let directory = storage::directory(&app)?;
    Ok(view(load(&directory, provider_id).await?.as_ref()))
}

struct Pending<'a> {
    state: &'a AuthState,
    id: String,
}
impl Drop for Pending<'_> {
    fn drop(&mut self) {
        if let Ok(mut pending) = self.state.0.lock() {
            pending.remove(&self.id);
        }
    }
}

#[tauri::command]
pub(crate) async fn chatgpt_sign_in(
    provider_id: String,
    app: AppHandle,
    state: State<'_, AuthState>,
) -> Result<SessionView, String> {
    check_provider(&app, &provider_id)?;
    let (sender, mut stop) = watch::channel(false);
    {
        let mut pending = state
            .0
            .lock()
            .map_err(|_| "ChatGPT sign-in state is unavailable.")?;
        if pending.contains_key(&provider_id) {
            return Err("ChatGPT sign-in is already in progress.".into());
        }
        pending.insert(provider_id.clone(), sender);
    }
    let _pending = Pending {
        state: &state,
        id: provider_id.clone(),
    };
    let directory = storage::directory(&app)?;
    if *stop.borrow() {
        return Err("ChatGPT sign-in was cancelled.".into());
    }
    let (previous, host) = sign_in_snapshot(&directory, &provider_id).await?;
    let mut expected_generation = previous.as_ref().map(|account| account.generation.clone());
    let listener = TcpListener::bind(("127.0.0.1", 0))
        .await
        .map_err(|_| "Cannot open the ChatGPT loopback callback listener.")?;
    let redirect = format!(
        "http://127.0.0.1:{}/auth/callback",
        listener
            .local_addr()
            .map_err(|_| "Callback listener is unavailable.")?
            .port()
    );
    let attempt = Attempt::new(
        redirect,
        previous
            .as_ref()
            .map(|registration| registration.client_id.clone()),
    );
    let id_hint = previous
        .as_ref()
        .and_then(|registration| registration.tokens.as_ref())
        .and_then(|tokens| tokens.id_token.as_deref());
    let email = previous
        .as_ref()
        .and_then(|registration| registration.identity.as_ref())
        .and_then(|identity| identity.email.as_deref());
    if *stop.borrow() {
        return Err("ChatGPT sign-in was cancelled.".into());
    }
    let request_consent = previous
        .as_ref()
        .and_then(|registration| registration.tokens.as_ref())
        .is_some_and(|tokens| {
            !tokens
                .scopes
                .iter()
                .any(|scope| scope == "chatgpt.tokens.use.direct")
        });
    let url = attempt.authorization_url(&host, id_hint, email, request_consent);
    app.opener()
        .open_url(url.as_str(), None::<&str>)
        .map_err(|_| "Cannot open the system browser for ChatGPT sign-in.")?;
    let (code, client_id) = callback(listener, &attempt, &mut stop).await?;
    let code = zeroize::Zeroizing::new(code);
    if *stop.borrow() {
        return Err("ChatGPT sign-in was cancelled.".into());
    }
    if previous.is_none() {
        // Preserve the issued client after an exchange failure, without marking
        // an unverified identity as signed in or granting plan permission.
        let generation = uuid::Uuid::new_v4().to_string();
        commit_sign_in(&directory, &provider_id, None, Registration {
            generation: generation.clone(), identity: None, client_id: client_id.clone(),
            host_id: host.clone(), tokens: None,
        }).await?;
        expected_generation = Some(generation);
    }

    let authenticate = async {
        let http = client()?;
        let response = http
            .post(TOKEN)
            .form(&[
                ("grant_type", "authorization_code"),
                ("client_id", &client_id),
                ("code", code.as_str()),
                ("code_verifier", &attempt.verifier),
                ("redirect_uri", &attempt.redirect),
                ("resource", RESOURCE),
            ])
            .send()
            .await
            .map_err(|_| "Cannot exchange the ChatGPT authorization code.")?;
        let value = token_response(response).await?;
        let token = value["id_token"]
            .as_str()
            .ok_or("ChatGPT did not return an ID token.")?;
        let identity = identity(
            &http,
            token,
            &client_id,
            Some(&attempt.nonce),
            previous
                .as_ref()
                .and_then(|registration| registration.identity.as_ref()),
        )
        .await?;
        Ok::<_, String>(Registration {
            generation: uuid::Uuid::new_v4().to_string(),
            identity: Some(identity),
            client_id,
            host_id: host,
            tokens: Some(token_set(&value, None)?),
        })
    };
    let registration = tokio::select! {
        result = authenticate => result?,
        _ = stop.changed() => return Err("ChatGPT sign-in was cancelled; the previous account was not changed.".into()),
    };
    if *stop.borrow() {
        return Err("ChatGPT sign-in was cancelled; the previous account was not changed.".into());
    }
    check_provider(&app, &provider_id)?;
    let result = view(Some(&registration));
    commit_sign_in(&directory, &provider_id, expected_generation.as_deref(), registration).await?;
    Ok(result)
}

#[tauri::command]
pub(crate) fn chatgpt_cancel_sign_in(
    provider_id: String,
    state: State<'_, AuthState>,
) -> Result<(), String> {
    let pending = state
        .0
        .lock()
        .map_err(|_| "ChatGPT sign-in state is unavailable.")?;
    if let Some(sender) = pending.get(&provider_id) {
        let _ = sender.send(true);
    }
    Ok(())
}

#[tauri::command]
pub(crate) async fn chatgpt_refresh(
    provider_id: String,
    app: AppHandle,
) -> Result<SessionView, String> {
    check_provider(&app, &provider_id)?;
    let directory = storage::directory(&app)?;
    let _provider = storage::provider_lock(&directory, &provider_id).await?;
    let registration = load(&directory, provider_id.clone())
        .await?
        .ok_or("Sign in with ChatGPT first.")?;
    let registration = renew_registration(&directory, &provider_id, registration).await?;
    Ok(view(Some(&registration)))
}

async fn renew_registration(directory: &Path, provider_id: &str, registration: Registration) -> Result<Registration, String> {
    renew_registration_at(directory,provider_id,registration,TOKEN).await
}

async fn renew_registration_at(directory: &Path, provider_id: &str, mut registration: Registration, endpoint: &str) -> Result<Registration,String> {
    let tokens = registration
        .tokens
        .as_ref()
        .ok_or("Reconnect this ChatGPT account first.")?;
    let now = chrono::Utc::now().timestamp();
    if tokens
        .earliest_refresh_at
        .is_some_and(|earliest| earliest > now)
    {
        return Ok(registration);
    }
    if tokens.expires_at > now + 120 {
        return Ok(registration);
    }
    let refresh = tokens
        .refresh
        .as_deref()
        .ok_or("This ChatGPT session cannot be renewed. Reconnect the account.")?;
    let http = client()?;
    let response = http
        .post(endpoint)
        .form(&[
            ("grant_type", "refresh_token"),
            ("client_id", &registration.client_id),
            ("refresh_token", refresh),
            ("resource", RESOURCE),
        ])
        .send()
        .await
        .map_err(|_| "Cannot renew the ChatGPT session. Existing credentials were not changed.")?;
    let status=response.status();
    if !status.is_success() {
        let value=json(response).await.unwrap_or_default();
        let code=token_error_code(&value);
        if unusable_refresh(status,code) {
            // The caller holds this provider's refresh lock. Retain registration and
            // identity, but never reuse a token set confirmed to be unusable.
            registration.tokens=None;
            save(directory,provider_id.into(),registration.clone()).await?;
            return Err(format!("ChatGPT session is no longer valid ({code}). Reconnect with ChatGPT in provider settings. Your account registration was preserved."));
        }
        return Err(token_error_message(status,&value));
    }
    let value = json(response).await?;
    if let Some(token) = value["id_token"].as_str() {
        identity(
            &http,
            token,
            &registration.client_id,
            None,
            registration.identity.as_ref(),
        )
        .await?;
    }
    let replacement = token_set(&value, Some(tokens))?;
    registration.tokens = Some(replacement);
    save(directory, provider_id.into(), registration.clone()).await?;
    Ok(registration)
}

// Tokens never cross the IPC boundary. Per-provider locks serialize refresh
// rotation; the shared storage lock is held only for short file operations.
pub(crate) async fn access_token(directory: &Path, provider_id: &str) -> Result<zeroize::Zeroizing<String>, String> {
    uuid::Uuid::parse_str(provider_id).map_err(|_| "Invalid ChatGPT provider ID.")?;
    let directory = directory.to_path_buf();
    let provider_id = provider_id.to_owned();
    // Stop may cancel a caller while the token endpoint is rotating a refresh
    // token. Finish the transaction and persist the replacement regardless.
    tokio::spawn(async move { access_token_locked(&directory, &provider_id).await })
        .await.map_err(|_| "ChatGPT credential renewal could not finish.".to_string())?
}

async fn access_token_locked(directory: &Path, provider_id: &str) -> Result<zeroize::Zeroizing<String>, String> {
    access_token_at(directory, provider_id, TOKEN).await
}

async fn access_token_at(directory: &Path, provider_id: &str, endpoint: &str) -> Result<zeroize::Zeroizing<String>, String> {
    let _provider = storage::provider_lock(directory, provider_id).await?;
    let registration = load(directory, provider_id.to_owned()).await?.ok_or("Open ChatGPT Plan account settings and sign in before running chats or tasks.")?;
    if registration.tokens.is_none() {return Err("ChatGPT session is disconnected. Reconnect with ChatGPT in provider settings.".into());}
    if !view(Some(&registration)).plan_enabled {
        return Err("ChatGPT plan permission was not granted. Reconnect and enable plan usage.".into());
    }
    let registration = renew_registration_at(directory, provider_id, registration, endpoint).await?;
    let tokens = registration.tokens.as_ref().ok_or("Reconnect this ChatGPT account.")?;
    if tokens.expires_at <= chrono::Utc::now().timestamp() {
        return Err("ChatGPT session has expired. Reconnect or wait until renewal is permitted.".into());
    }
    if !view(Some(&registration)).plan_enabled {
        return Err("ChatGPT plan permission is no longer granted. Reconnect the account.".into());
    }
    Ok(zeroize::Zeroizing::new(tokens.access.clone()))
}

pub(crate) async fn access_for_app(app: &AppHandle, provider_id: &str) -> Result<zeroize::Zeroizing<String>, String> {
    check_provider(app, provider_id)?;
    let directory = storage::directory(app)?;
    access_token(&directory, provider_id).await
}

#[tauri::command]
pub(crate) async fn chatgpt_sign_out(
    provider_id: String,
    app: AppHandle,
) -> Result<SessionView, String> {
    check_provider(&app, &provider_id)?;
    let directory = storage::directory(&app)?;
    let _provider = storage::provider_lock(&directory, &provider_id).await?;
    let Some(mut registration) = load(&directory, provider_id.clone()).await? else {
        return Ok(view(None));
    };
    let mut confirmed = registration.tokens.is_none();
    if let Some(refresh) = registration
        .tokens
        .as_ref()
        .and_then(|tokens| tokens.refresh.as_deref())
    {
        let revoke = async {
            let http = client()?;
            let metadata = discovery(&http).await?;
            let url = protocol::trusted_endpoint(
                metadata["revocation_endpoint"]
                    .as_str()
                    .ok_or("Missing revocation endpoint.")?,
            )?;
            for attempt in 0..2 {
                let result = http
                    .post(url.clone())
                    .form(&[
                        ("token", refresh),
                        ("token_type_hint", "refresh_token"),
                        ("client_id", &registration.client_id),
                    ])
                    .send()
                    .await;
                if result
                    .as_ref()
                    .is_ok_and(|response| response.status() == reqwest::StatusCode::OK)
                {
                    return Ok::<_, String>(true);
                }
                if attempt == 0 {
                    tokio::time::sleep(Duration::from_secs(1)).await;
                }
            }
            Ok(false)
        }
        .await;
        confirmed = revoke.unwrap_or(false);
    }
    registration.tokens = None;
    registration.generation = uuid::Uuid::new_v4().to_string();
    let mut result = view(Some(&registration));
    if !confirmed {
        result.warning = Some("Signed out locally. Remote revocation was not confirmed; disconnect Chatmark in ChatGPT Settings if needed.".into());
    }
    save(&directory, provider_id, registration).await?;
    Ok(result)
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn registration(scopes: &str) -> Registration {
        let value = json!({"access_token":"secret-access","refresh_token":"secret-refresh","id_token":"secret-id","token_type":"Bearer","expires_in":3600,"scope":scopes});
        Registration {
            generation: String::new(),
            identity: Some(Identity {
                issuer: ISSUER.into(),
                subject: "subject".into(),
                email: Some("person@example.com".into()),
            }),
            client_id: "oaiapp_test".into(),
            host_id: "urn:uuid:host".into(),
            tokens: Some(token_set(&value, None).unwrap()),
        }
    }

    fn token_server(status: u16, body: String) -> (String, std::thread::JoinHandle<()>) {
        use crate::test_support::{serve, Response};
        serve(vec![Response::new(status, "application/json", body)], |request| {
            let form = std::str::from_utf8(&request.body).unwrap();
            assert!(form.contains("grant_type=refresh_token"));
            assert!(form.contains("client_id=oaiapp_test"));
            assert!(form.contains("refresh_token=secret-refresh"));
        })
    }

    fn expiring_registration()->Registration {
        let mut value=registration(protocol::SCOPES);value.tokens.as_mut().unwrap().expires_at=chrono::Utc::now().timestamp()+30;value
    }

    #[tokio::test]
    async fn pending_browser_sign_in_does_not_block_tokens_or_restore_a_signed_out_session() {
        let directory = tempfile::tempdir().unwrap();
        let id = uuid::Uuid::new_v4().to_string();
        let other = uuid::Uuid::new_v4().to_string();
        save(directory.path(), id.clone(), registration(protocol::SCOPES)).await.unwrap();
        save(directory.path(), other.clone(), registration(protocol::SCOPES)).await.unwrap();
        let (previous, _) = sign_in_snapshot(directory.path(), &id).await.unwrap();
        let listener = TcpListener::bind(("127.0.0.1", 0)).await.unwrap();
        let attempt = Attempt::new(format!("http://{}/auth/callback", listener.local_addr().unwrap()), None);
        let (cancel, mut stop) = watch::channel(false);
        let waiting = tokio::spawn(async move { callback(listener, &attempt, &mut stop).await });
        for provider in [&id, &other] {
            let token = tokio::time::timeout(Duration::from_secs(2), access_token(directory.path(), provider)).await.unwrap().unwrap();
            assert_eq!(token.as_str(), "secret-access");
        }
        assert!(!waiting.is_finished());
        cancel.send(true).unwrap();
        assert!(waiting.await.unwrap().unwrap_err().contains("cancelled"));
        let mut signed_out = previous.clone().unwrap();
        signed_out.generation = uuid::Uuid::new_v4().to_string();
        signed_out.tokens = None;
        save(directory.path(), id.clone(), signed_out).await.unwrap();
        let result = commit_sign_in(directory.path(), &id, previous.as_ref().map(|account| account.generation.as_str()), registration(protocol::SCOPES)).await;
        assert!(result.unwrap_err().contains("account changed"));
        assert!(load(directory.path(), id).await.unwrap().unwrap().tokens.is_none());
        assert!(load(directory.path(), other).await.unwrap().unwrap().tokens.is_some());
    }

    #[tokio::test]
    async fn slow_refresh_leaves_other_accounts_available_and_rotates_once_for_concurrent_callers() {
        use crate::test_support::{serve, Response};
        let directory = tempfile::tempdir().unwrap();
        let id = uuid::Uuid::new_v4().to_string();
        let other = uuid::Uuid::new_v4().to_string();
        save(directory.path(), id.clone(), expiring_registration()).await.unwrap();
        save(directory.path(), other.clone(), registration(protocol::SCOPES)).await.unwrap();
        let (received, started) = tokio::sync::oneshot::channel();
        let (release, gate) = std::sync::mpsc::channel();
        let mut received = Some(received);
        let body = json!({"access_token":"renewed-access","refresh_token":"rotated-refresh","token_type":"Bearer","expires_in":3600}).to_string();
        let (endpoint, server) = serve(vec![Response::new(200, "application/json", body)], move |_| {
            received.take().unwrap().send(()).unwrap();
            gate.recv_timeout(Duration::from_secs(5)).unwrap();
        });
        let first = {
            let folder = directory.path().to_path_buf(); let id = id.clone(); let endpoint = endpoint.clone();
            tokio::spawn(async move { access_token_at(&folder, &id, &endpoint).await })
        };
        tokio::time::timeout(Duration::from_secs(2), started).await.unwrap().unwrap();
        let second = {
            let folder = directory.path().to_path_buf(); let id = id.clone();
            tokio::spawn(async move { access_token_at(&folder, &id, &endpoint).await })
        };
        let token = tokio::time::timeout(Duration::from_secs(2), access_token(directory.path(), &other)).await.unwrap().unwrap();
        assert_eq!(token.as_str(), "secret-access");
        assert!(tokio::time::timeout(Duration::from_secs(2), load(directory.path(), id.clone())).await.unwrap().unwrap().is_some());
        release.send(()).unwrap();
        assert_eq!(first.await.unwrap().unwrap().as_str(), "renewed-access");
        assert_eq!(second.await.unwrap().unwrap().as_str(), "renewed-access");
        server.join().unwrap();
        assert_eq!(load(directory.path(), id).await.unwrap().unwrap().tokens.as_ref().unwrap().refresh.as_deref(), Some("rotated-refresh"));
    }

    #[tokio::test]
    async fn terminal_refresh_errors_clear_only_tokens_and_preserve_account_registration() {
        for code in ["invalid_grant","invalid_refresh_token","token_expired","refresh_token_expired","refresh_token_invalidated","refresh_token_reused"] {
            for nested in [false,true] {
                let directory=tempfile::tempdir().unwrap();let id=uuid::Uuid::new_v4().to_string();let other_id=uuid::Uuid::new_v4().to_string();
                let before=expiring_registration();let other=registration(protocol::SCOPES);
                let _lock=storage::provider_lock(directory.path(), &id).await.unwrap();
                storage::save(directory.path(),&id,&before).unwrap();storage::save(directory.path(),&other_id,&other).unwrap();
                let body=if nested {json!({"error":{"code":code,"message":"private response details"}})}else{json!({"error":code,"error_description":"private response details"})};
                let (endpoint,worker)=token_server(if nested{401}else{400},body.to_string());
                let error=renew_registration_at(directory.path(),&id,before.clone(),&endpoint).await.err().unwrap();worker.join().unwrap();
                assert!(error.contains("Reconnect with ChatGPT"));assert!(error.contains(code));assert!(!error.contains("private response details"));
                let stored=storage::load(directory.path(),&id).unwrap().unwrap();assert!(stored.tokens.is_none());
                assert_eq!(stored.client_id,before.client_id);assert_eq!(stored.host_id,before.host_id);
                assert_eq!(serde_json::to_value(&stored.identity).unwrap(),serde_json::to_value(&before.identity).unwrap());
                let session=view(Some(&stored));assert!(session.registered);assert!(!session.signed_in);assert!(!session.can_refresh);assert_eq!(session.email.as_deref(),Some("person@example.com"));
                assert_eq!(serde_json::to_value(storage::load(directory.path(),&other_id).unwrap()).unwrap(),serde_json::to_value(Some(&other)).unwrap());
            }
        }
    }

    #[tokio::test]
    async fn transient_unknown_and_client_errors_never_erase_saved_tokens() {
        for (status,body) in [(503,json!({"error":"invalid_grant"}).to_string()),(400,json!({"error":"invalid_client"}).to_string()),(429,json!({"error":"invalid_refresh_token"}).to_string()),(401,json!({"error":"unknown_error"}).to_string()),(502,"<html>Unavailable</html>".into()),(400,json!({"error_description":"invalid_grant"}).to_string())] {
            let directory=tempfile::tempdir().unwrap();let id=uuid::Uuid::new_v4().to_string();let before=expiring_registration();
            let _lock=storage::provider_lock(directory.path(), &id).await.unwrap();storage::save(directory.path(),&id,&before).unwrap();
            let (endpoint,worker)=token_server(status,body);assert!(renew_registration_at(directory.path(),&id,before.clone(),&endpoint).await.is_err());worker.join().unwrap();
            assert_eq!(serde_json::to_value(storage::load(directory.path(),&id).unwrap()).unwrap(),serde_json::to_value(Some(&before)).unwrap());
        }
    }

    #[tokio::test]
    async fn network_failure_preserves_credentials_and_success_rotates_them() {
        let directory=tempfile::tempdir().unwrap();let id=uuid::Uuid::new_v4().to_string();let before=expiring_registration();
        let _lock=storage::provider_lock(directory.path(), &id).await.unwrap();storage::save(directory.path(),&id,&before).unwrap();
        let listener=std::net::TcpListener::bind("127.0.0.1:0").unwrap();let endpoint=format!("http://{}",listener.local_addr().unwrap());drop(listener);
        assert!(renew_registration_at(directory.path(),&id,before.clone(),&endpoint).await.is_err());
        assert_eq!(storage::load(directory.path(),&id).unwrap().unwrap().tokens.as_ref().unwrap().refresh.as_deref(),Some("secret-refresh"));
        let (endpoint,worker)=token_server(200,json!({"access_token":"rotated-access","refresh_token":"rotated-refresh","expires_in":3600,"token_type":"Bearer"}).to_string());
        let renewed=renew_registration_at(directory.path(),&id,before,&endpoint).await.unwrap();worker.join().unwrap();
        assert_eq!(renewed.tokens.as_ref().unwrap().access,"rotated-access");
        assert_eq!(storage::load(directory.path(),&id).unwrap().unwrap().tokens.as_ref().unwrap().refresh.as_deref(),Some("rotated-refresh"));
    }

    #[tokio::test]
    async fn disconnected_registration_requests_reconnect_without_using_network() {
        let directory=tempfile::tempdir().unwrap();let id=uuid::Uuid::new_v4().to_string();let mut saved=registration(protocol::SCOPES);saved.tokens=None;
        storage::save(directory.path(),&id,&saved).unwrap();
        assert!(access_token(directory.path(),&id).await.err().unwrap().contains("Reconnect with ChatGPT"));
        assert!(storage::load(directory.path(),&id).unwrap().unwrap().tokens.is_none());
    }
    #[test]
    fn identity_only_sign_in_does_not_enable_plan_permission() {
        let registration = registration("openid profile email");
        let status = view(Some(&registration));
        assert!(status.signed_in);
        assert!(!status.plan_enabled);
        assert!(!view(None).signed_in);
        let registration = Registration {
            tokens: None,
            ..registration
        };
        assert!(!view(Some(&registration)).signed_in);
    }
    #[test]
    fn public_session_never_serializes_credentials_or_registration_identifiers() {
        let registration = registration(protocol::SCOPES);
        let serialized = serde_json::to_string(&view(Some(&registration))).unwrap();
        assert!(serialized.contains("person@example.com"));
        for secret in [
            "secret-access",
            "secret-refresh",
            "secret-id",
            "oaiapp_test",
            "urn:uuid:host",
            "subject",
        ] {
            assert!(!serialized.contains(secret));
        }
    }
    #[test]
    fn refresh_replaces_tokens_and_retains_scopes_when_omitted() {
        let registration = registration(protocol::SCOPES);
        let old = registration.tokens.as_ref().unwrap();
        let value = json!({"access_token":"new-access","refresh_token":"new-refresh","token_type":"Bearer","expires_in":3600});
        let new = token_set(&value, Some(old)).unwrap();
        assert_eq!(new.access, "new-access");
        assert_eq!(new.refresh.as_deref(), Some("new-refresh"));
        assert_eq!(new.scopes, old.scopes);
        let mut invalid = value.clone();
        invalid.as_object_mut().unwrap().remove("refresh_token");
        assert!(token_set(&invalid, Some(old)).is_err());
        assert_eq!(old.refresh.as_deref(), Some("secret-refresh"));
    }
    #[tokio::test]
    async fn loopback_callback_ignores_bad_state_before_accepting_the_valid_code() {
        let listener = TcpListener::bind(("127.0.0.1", 0)).await.unwrap();
        let address = listener.local_addr().unwrap();
        let attempt = Attempt::new(format!("http://{address}/auth/callback"), None);
        let valid_url = format!(
            "http://{address}/auth/callback?state={}&code=code&client_id=oaiapp_new",
            attempt.state
        );
        let (_sender, mut stop) = watch::channel(false);
        let pending = tokio::spawn(async move { callback(listener, &attempt, &mut stop).await });
        let bad = Client::new()
            .get(format!(
                "http://{address}/auth/callback?state=wrong&code=code&client_id=oaiapp_bad"
            ))
            .send()
            .await
            .unwrap();
        assert_eq!(bad.status(), reqwest::StatusCode::BAD_REQUEST);
        assert_eq!(
            Client::new().get(valid_url).send().await.unwrap().status(),
            reqwest::StatusCode::OK
        );
        assert_eq!(
            pending.await.unwrap().unwrap(),
            ("code".into(), "oaiapp_new".into())
        );
    }
    #[tokio::test]
    async fn cancelling_sign_in_closes_the_loopback_listener() {
        let listener = TcpListener::bind(("127.0.0.1", 0)).await.unwrap();
        let address = listener.local_addr().unwrap();
        let attempt = Attempt::new(format!("http://{address}/auth/callback"), None);
        let (sender, mut stop) = watch::channel(false);
        sender.send(true).unwrap();
        assert!(callback(listener, &attempt, &mut stop)
            .await
            .unwrap_err()
            .contains("cancelled"));
        assert!(tokio::net::TcpStream::connect(address).await.is_err());
    }
}
