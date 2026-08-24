use std::env;
use std::fs;
use std::path::Path;

/// Resolved desktop feature flags.
///
/// The desktop app can be built/run in several configurations:
/// - `host`: bundle and spawn the xalletd daemon (a device host node with its
///   own local gateway). When off, the app runs as a link node with no daemon.
/// - `macosVirtualization`: sign and enable the Apple Virtualization.framework
///   (vz) VM runner. Only meaningful on macOS host builds that boot guests.
#[derive(Debug, Clone)]
pub struct DesktopFeatures {
    pub host: bool,
    pub macos_virtualization: bool,
}

impl Default for DesktopFeatures {
    fn default() -> Self {
        Self {
            host: true,
            macos_virtualization: false,
        }
    }
}

fn bool_env(value: Option<&str>) -> Option<bool> {
    match value.map(str::trim) {
        Some(v) if v.is_empty() => None,
        Some(v) => Some(!matches!(
            v.to_ascii_lowercase().as_str(),
            "0" | "false" | "no" | "off"
        )),
        None => None,
    }
}

impl DesktopFeatures {
    /// Load features from the build config file (when present) with env-flag
    /// overrides. Resolution order: defaults <- config file <- per-feature env
    /// <- coarse `XALLET_FEATURES` CSV.
    pub fn load(root: &Path) -> Self {
        let mut features = Self::default();
        apply_config_file(&mut features, root);

        if let Some(v) = bool_env(env::var("XALLET_HOST").ok().as_deref()) {
            features.host = v;
        }
        if let Some(v) = bool_env(env::var("XALLET_MACOS_VIRTUALIZATION").ok().as_deref()) {
            features.macos_virtualization = v;
        }

        if let Ok(coarse) = env::var("XALLET_FEATURES") {
            let enabled: std::collections::HashSet<_> = coarse
                .split(',')
                .map(str::trim)
                .filter(|part| !part.is_empty())
                .collect();
            features.host = enabled.contains("host");
            features.macos_virtualization = enabled.contains("macosVirtualization");
        }

        // vz runs inside the daemon, so it is meaningless without a host.
        if !features.host {
            features.macos_virtualization = false;
        }

        features
    }

    pub fn summary(&self) -> String {
        let mut enabled = Vec::new();
        if self.host {
            enabled.push("host");
        }
        if self.macos_virtualization {
            enabled.push("macosVirtualization");
        }
        if enabled.is_empty() {
            "(none)".to_string()
        } else {
            enabled.join(", ")
        }
    }
}

fn apply_config_file(features: &mut DesktopFeatures, root: &Path) {
    let config_path = root.join("frontend/apps/desktop-application/desktop-features.json");
    let Ok(contents) = fs::read_to_string(&config_path) else {
        return;
    };
    let Ok(config) = serde_json::from_str::<serde_json::Value>(&contents) else {
        return;
    };
    if let Some(host) = config
        .get("host")
        .and_then(|v| v.get("enabled"))
        .and_then(serde_json::Value::as_bool)
    {
        features.host = host;
    }
    if let Some(vz) = config
        .get("macosVirtualization")
        .and_then(|v| v.get("enabled"))
        .and_then(serde_json::Value::as_bool)
    {
        features.macos_virtualization = vz;
    }
}
