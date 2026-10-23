use base64::{engine::general_purpose::URL_SAFE_NO_PAD, Engine};
use chacha20poly1305::aead::{rand_core::RngCore, OsRng};
use jsonwebtoken::{decode, decode_header, jwk::JwkSet, Algorithm, DecodingKey, Validation};
use reqwest::Url;
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use std::collections::HashMap;
use zeroize::Zeroize;

pub(super) const ISSUER: &str = "https://auth.openai.com";
pub(super) const RESOURCE: &str = "https://api.openai.com/v1";
pub(super) const AUTHORIZE: &str = "https://auth.openai.com/api/accounts/authorize";
pub(super) const TOKEN: &str = "https://auth.openai.com/api/accounts/oauth/token";
pub(super) const DYNAMIC_CLIENT: &str = "dynamic_agent_client";
pub(super) const SCOPES: &str =
    "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct";

pub(super) fn secret() -> String {
    let mut bytes = [0; 32];
    OsRng.fill_bytes(&mut bytes);
    let value = URL_SAFE_NO_PAD.encode(bytes);
    bytes.zeroize();
    value
}

pub(super) struct Attempt {
    pub state: String,
    pub nonce: String,
    pub verifier: String,
    pub redirect: String,
    pub client_id: Option<String>,
}

impl Drop for Attempt {
    fn drop(&mut self) {
        self.state.zeroize();
        self.nonce.zeroize();
        self.verifier.zeroize();
    }
}

impl Attempt {
    pub fn new(redirect: String, client_id: Option<String>) -> Self {
        Self {
            state: secret(),
            nonce: secret(),
            verifier: secret(),
            redirect,
            client_id,
        }
    }

    pub fn authorization_url(
        &self,
        host_id: &str,
        id_hint: Option<&str>,
        email: Option<&str>,
        request_consent: bool,
    ) -> Url {
        let mut url = Url::parse(AUTHORIZE).expect("Static OAuth authorization URL");
        {
            let mut query = url.query_pairs_mut();
            query.extend_pairs([
                (
                    "client_id",
                    self.client_id.as_deref().unwrap_or(DYNAMIC_CLIENT),
                ),
                ("ext_agent_host_id", host_id),
                ("response_type", "code"),
                ("redirect_uri", &self.redirect),
                ("scope", SCOPES),
                ("resource", RESOURCE),
                ("state", &self.state),
                ("nonce", &self.nonce),
                ("code_challenge_method", "S256"),
                (
                    "code_challenge",
                    &URL_SAFE_NO_PAD.encode(Sha256::digest(self.verifier.as_bytes())),
                ),
            ]);
            if self.client_id.is_none() {
                query.append_pair("agent_name_hint", "Chatmark");
            } else {
                if request_consent {
                    query.append_pair("prompt", "consent");
                }
                if let Some(hint) = id_hint {
                    query.append_pair("id_token_hint", hint);
                }
                if let Some(email) = email {
                    query.append_pair("login_hint", email);
                }
            }
        }
        url
    }

    pub fn callback(&self, target: &str) -> Result<(String, String), &'static str> {
        if !target.starts_with("/auth/callback?") {
            return Err("Unexpected callback path.");
        }
        let url =
            Url::parse(&format!("http://127.0.0.1{target}")).map_err(|_| "Invalid callback.")?;
        let mut fields = HashMap::new();
        for (key, value) in url.query_pairs() {
            if fields.insert(key.to_string(), value.to_string()).is_some() {
                return Err("Duplicate callback parameter.");
            }
        }
        if fields.get("state") != Some(&self.state) {
            return Err("OAuth state does not match.");
        }
        if let Some(error) = fields.get("error") {
            return Err(if error == "access_denied" {
                "ChatGPT sign-in was declined."
            } else {
                "ChatGPT sign-in was not authorized."
            });
        }
        let client = match (&self.client_id, fields.get("client_id")) {
            (Some(expected), Some(actual)) if expected != actual => {
                return Err("OAuth client does not match the selected account.")
            }
            (Some(expected), _) => expected.clone(),
            (None, Some(issued)) if issued.starts_with("oaiapp_") => issued.clone(),
            _ => return Err("Registration did not return an issued client ID."),
        };
        let code = fields
            .get("code")
            .filter(|value| !value.is_empty())
            .ok_or("Callback has no authorization code.")?;
        Ok((code.clone(), client))
    }

    pub fn has_state(&self, target: &str) -> bool {
        Url::parse(&format!("http://127.0.0.1{target}"))
            .ok()
            .is_some_and(|url| {
                url.path() == "/auth/callback"
                    && url
                        .query_pairs()
                        .any(|(key, value)| key == "state" && value == self.state)
            })
    }
}

#[derive(Clone, Serialize, Deserialize, PartialEq, Eq)]
pub(super) struct Identity {
    pub issuer: String,
    pub subject: String,
    pub email: Option<String>,
}

#[derive(Deserialize)]
struct Claims {
    iss: String,
    sub: String,
    aud: serde_json::Value,
    azp: Option<String>,
    nonce: Option<String>,
    email: Option<String>,
    #[serde(default)]
    email_verified: bool,
}

pub(super) fn validate_identity(
    token: &str,
    keys: &JwkSet,
    client: &str,
    nonce: Option<&str>,
    previous: Option<&Identity>,
) -> Result<Identity, String> {
    let invalid = || "ChatGPT ID token signature or claims validation failed.".to_string();
    let header = decode_header(token).map_err(|_| invalid())?;
    if !matches!(header.alg, Algorithm::RS256 | Algorithm::ES256) {
        return Err(invalid());
    }
    let key = keys
        .find(header.kid.as_deref().ok_or_else(invalid)?)
        .ok_or_else(invalid)?;
    let key = DecodingKey::from_jwk(key).map_err(|_| invalid())?;
    let mut validation = Validation::new(header.alg);
    validation.set_issuer(&[ISSUER]);
    validation.set_audience(&[client]);
    validation.set_required_spec_claims(&["exp", "iss", "aud", "sub"]);
    validation.validate_nbf = true;
    validation.leeway = 30;
    let claims = decode::<Claims>(token, &key, &validation)
        .map_err(|_| invalid())?
        .claims;
    if claims.azp.as_deref().is_some_and(|party| party != client)
        || (claims
            .aud
            .as_array()
            .is_some_and(|audiences| audiences.len() > 1)
            && claims.azp.as_deref() != Some(client))
    {
        return Err(invalid());
    }
    if claims.sub.is_empty()
        || nonce.is_some_and(|expected| claims.nonce.as_deref() != Some(expected))
    {
        return Err(invalid());
    }
    let identity = Identity {
        issuer: claims.iss,
        subject: claims.sub,
        email: claims.email.filter(|_| claims.email_verified),
    };
    if previous.is_some_and(|old| old.issuer != identity.issuer || old.subject != identity.subject)
    {
        return Err("ChatGPT sign-in returned a different identity. Add a separate provider for another account.".into());
    }
    Ok(identity)
}

pub(super) fn trusted_endpoint(value: &str) -> Result<Url, String> {
    let url =
        Url::parse(value).map_err(|_| "Invalid OpenAI authentication endpoint.".to_string())?;
    if url.scheme() != "https"
        || url.host_str() != Some("auth.openai.com")
        || url.port_or_known_default() != Some(443)
        || !url.username().is_empty()
        || url.password().is_some()
        || url.fragment().is_some()
        || url.query().is_some()
    {
        return Err("Untrusted OpenAI authentication endpoint.".into());
    }
    Ok(url)
}

#[cfg(test)]
mod tests {
    use super::*;
    use jsonwebtoken::{encode, EncodingKey, Header};
    use ring::{
        rand::SystemRandom,
        signature::{self, KeyPair},
    };
    use serde_json::{json, Value};

    fn signed(mut claims: Value) -> (String, JwkSet) {
        let random = SystemRandom::new();
        let private = signature::EcdsaKeyPair::generate_pkcs8(
            &signature::ECDSA_P256_SHA256_ASN1_SIGNING,
            &random,
        )
        .unwrap();
        let pair = signature::EcdsaKeyPair::from_pkcs8(
            &signature::ECDSA_P256_SHA256_ASN1_SIGNING,
            private.as_ref(),
            &random,
        )
        .unwrap();
        let public = pair.public_key().as_ref();
        let keys = serde_json::from_value(json!({"keys":[{"kid":"test","kty":"EC","crv":"P-256","x":URL_SAFE_NO_PAD.encode(&public[1..33]),"y":URL_SAFE_NO_PAD.encode(&public[33..]),"alg":"ES256","use":"sig"}]})).unwrap();
        if claims.get("exp").is_none() {
            claims["exp"] = json!(chrono::Utc::now().timestamp() + 3600);
        }
        let mut header = Header::new(Algorithm::ES256);
        header.kid = Some("test".into());
        (
            encode(
                &header,
                &claims,
                &EncodingKey::from_ec_der(private.as_ref()),
            )
            .unwrap(),
            keys,
        )
    }
    fn claims() -> Value {
        json!({"iss":ISSUER,"sub":"account-one","aud":"oaiapp_test","nonce":"expected-nonce","email":"person@example.com","email_verified":true})
    }

    #[test]
    fn first_sign_in_uses_pkce_and_dynamic_registration_without_secrets() {
        let attempt = Attempt::new("http://127.0.0.1:54321/auth/callback".into(), None);
        let url = attempt.authorization_url("urn:uuid:host", None, None, false);
        let query: HashMap<_, _> = url.query_pairs().into_owned().collect();
        assert_eq!(query["client_id"], DYNAMIC_CLIENT);
        assert_eq!(query["agent_name_hint"], "Chatmark");
        assert_eq!(query["resource"], RESOURCE);
        assert_eq!(query["scope"], SCOPES);
        assert_eq!(
            query["code_challenge"],
            URL_SAFE_NO_PAD.encode(Sha256::digest(attempt.verifier.as_bytes()))
        );
        assert_eq!(attempt.verifier.len(), 43);
        assert_eq!(attempt.state.len(), 43);
        assert_ne!(attempt.state, attempt.nonce);
        assert!(!query.contains_key("code_verifier"));
        assert!(!query.contains_key("client_secret"));
        assert_eq!(query["redirect_uri"], attempt.redirect);
    }
    #[test]
    fn returning_sign_in_keeps_client_host_and_account_hints_separate() {
        let attempt = Attempt::new(
            "http://127.0.0.1:54321/auth/callback".into(),
            Some("oaiapp_saved".into()),
        );
        let url = attempt.authorization_url(
            "urn:uuid:same-host",
            Some("retained-id-token"),
            Some("person@example.com"),
            true,
        );
        let query: HashMap<_, _> = url.query_pairs().into_owned().collect();
        assert_eq!(query["client_id"], "oaiapp_saved");
        assert_eq!(query["ext_agent_host_id"], "urn:uuid:same-host");
        assert_eq!(query["id_token_hint"], "retained-id-token");
        assert!(!query.contains_key("agent_name_hint"));
        assert_eq!(query["prompt"], "consent");
    }
    #[test]
    fn callback_validates_state_issued_client_and_duplicate_parameters() {
        let attempt = Attempt::new("http://127.0.0.1:54321/auth/callback".into(), None);
        let target = format!(
            "/auth/callback?state={}&code=secret-code&client_id=oaiapp_new",
            attempt.state
        );
        assert_eq!(
            attempt.callback(&target).unwrap(),
            ("secret-code".into(), "oaiapp_new".into())
        );
        assert!(attempt
            .callback(&target.replace(&attempt.state, "wrong"))
            .is_err());
        assert!(attempt.callback(&format!("{target}&code=second")).is_err());
        assert!(attempt
            .callback(&target.replace("oaiapp_new", DYNAMIC_CLIENT))
            .is_err());
        assert!(attempt
            .callback(&target.replace("/auth/callback", "/callback"))
            .is_err());
        let returning = Attempt::new(attempt.redirect.clone(), Some("oaiapp_saved".into()));
        assert!(returning
            .callback(&format!(
                "/auth/callback?state={}&code=code&client_id=oaiapp_other",
                returning.state
            ))
            .is_err());
        assert_eq!(
            returning
                .callback(&format!(
                    "/auth/callback?state={}&code=code",
                    returning.state
                ))
                .unwrap()
                .1,
            "oaiapp_saved"
        );
    }
    #[test]
    fn validates_denial_state_before_reporting_declined_consent() {
        let attempt = Attempt::new("http://127.0.0.1:1/auth/callback".into(), None);
        assert_eq!(
            attempt
                .callback("/auth/callback?state=wrong&error=access_denied")
                .unwrap_err(),
            "OAuth state does not match."
        );
        assert_eq!(
            attempt
                .callback(&format!(
                    "/auth/callback?state={}&error=access_denied",
                    attempt.state
                ))
                .unwrap_err(),
            "ChatGPT sign-in was declined."
        );
    }
    #[test]
    fn verifies_a_signed_id_token_and_returns_only_verified_identity() {
        let (token, keys) = signed(claims());
        let identity =
            validate_identity(&token, &keys, "oaiapp_test", Some("expected-nonce"), None).unwrap();
        assert_eq!(identity.subject, "account-one");
        assert_eq!(identity.email.as_deref(), Some("person@example.com"));
        let (token, wrong_keys) = signed(claims());
        assert!(
            validate_identity(&token, &keys, "oaiapp_test", Some("expected-nonce"), None).is_err()
        );
        assert!(validate_identity(
            &token,
            &wrong_keys,
            "oaiapp_test",
            Some("wrong-nonce"),
            None
        )
        .is_err());
    }
    #[test]
    fn rejects_wrong_issuer_audience_expiry_and_account_substitution() {
        for (field, value) in [
            ("iss", json!("https://attacker.example")),
            ("aud", json!("another-client")),
            ("exp", json!(chrono::Utc::now().timestamp() - 3600)),
            ("nbf", json!(chrono::Utc::now().timestamp() + 3600)),
        ] {
            let mut data = claims();
            data[field] = value;
            let (token, keys) = signed(data);
            assert!(
                validate_identity(&token, &keys, "oaiapp_test", Some("expected-nonce"), None)
                    .is_err(),
                "{field}"
            );
        }
        let (token, keys) = signed(claims());
        let old = Identity {
            issuer: ISSUER.into(),
            subject: "different-account".into(),
            email: Some("person@example.com".into()),
        };
        assert!(validate_identity(
            &token,
            &keys,
            "oaiapp_test",
            Some("expected-nonce"),
            Some(&old)
        )
        .is_err());
    }
    #[test]
    fn rejects_unsigned_or_symmetric_tokens_and_untrusted_endpoints() {
        let token = encode(
            &Header::default(),
            &claims(),
            &EncodingKey::from_secret(b"not-a-public-key"),
        )
        .unwrap();
        assert!(
            validate_identity(&token, &JwkSet { keys: vec![] }, "oaiapp_test", None, None).is_err()
        );
        for url in [
            "http://auth.openai.com/keys",
            "https://auth.openai.com.attacker.example/keys",
            "https://user:password@auth.openai.com/keys",
            "https://127.0.0.1/keys",
            "https://auth.openai.com:444/keys",
        ] {
            assert!(trusted_endpoint(url).is_err());
        }
        assert!(trusted_endpoint("https://auth.openai.com/.well-known/jwks.json").is_ok());
    }
    #[test]
    fn multiple_audiences_require_the_selected_authorized_party() {
        let mut data = claims();
        data["aud"] = json!(["oaiapp_test", "other"]);
        let (token, keys) = signed(data.clone());
        assert!(
            validate_identity(&token, &keys, "oaiapp_test", Some("expected-nonce"), None).is_err()
        );
        data["azp"] = json!("oaiapp_test");
        let (token, keys) = signed(data);
        assert!(
            validate_identity(&token, &keys, "oaiapp_test", Some("expected-nonce"), None).is_ok()
        );
    }
}
