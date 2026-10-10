//! Fresh request-only clock context, never persisted in conversation Markdown.
use chrono::{DateTime, FixedOffset, Local, Utc};
use serde::Serialize;

#[derive(Serialize)]
pub(crate) struct CurrentDateTime {
    pub local_date: String,
    pub local_time: String,
    pub local_datetime: String,
    pub timezone: Option<String>,
    pub utc_offset: String,
    pub utc_datetime: String,
}

impl CurrentDateTime {
    fn at(now: DateTime<FixedOffset>, timezone: Option<String>) -> Self {
        Self {
            local_date: now.format("%Y-%m-%d").to_string(),
            local_time: now.format("%H:%M:%S").to_string(),
            local_datetime: now.to_rfc3339(),
            timezone,
            utc_offset: now.format("%:z").to_string(),
            utc_datetime: now.with_timezone(&Utc).to_rfc3339(),
        }
    }

    pub(crate) fn now() -> Self {
        Self::at(
            Local::now().fixed_offset(),
            iana_time_zone::get_timezone().ok(),
        )
    }

    pub(crate) fn system_prompt(&self) -> String {
        let timezone = self.timezone.clone().unwrap_or_else(|| {
            format!("UTC{} (system timezone name unavailable)", self.utc_offset)
        });
        format!("Chatmark runtime context (current computer clock, refreshed for this request):\nCurrent local date: {}\nCurrent local time: {}\nTimezone: {}\nUTC offset: {}\nInterpret today, current, latest, and recent relative to this date unless the user specifies another period or timezone. This date does not establish what has happened recently. Verify time-sensitive claims with web tools when they are offered; otherwise disclose that recent facts cannot be verified. Do not invent access to unavailable tools.",self.local_date,self.local_time,timezone,self.utc_offset)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn uses_local_calendar_date_and_named_timezone_at_a_utc_day_boundary() {
        let clock = CurrentDateTime::at(
            DateTime::parse_from_rfc3339("2026-10-10T00:15:00+03:00").unwrap(),
            Some("Europe/Kyiv".into()),
        );
        assert_eq!(clock.local_date, "2026-10-10");
        assert!(clock.utc_datetime.starts_with("2026-10-09T21:15:00"));
        assert_eq!(clock.utc_offset, "+03:00");
        let prompt = clock.system_prompt();
        assert!(prompt.contains("Current local date: 2026-10-10"));
        assert!(prompt.contains("Timezone: Europe/Kyiv"));
    }
    #[test]
    fn provides_an_offset_when_timezone_detection_is_unavailable() {
        let clock = CurrentDateTime::at(
            DateTime::parse_from_rfc3339("2026-10-10T20:00:00-04:00").unwrap(),
            None,
        );
        assert!(clock.system_prompt().contains("Timezone: UTC-04:00"));
        assert_eq!(clock.timezone, None);
    }
}
