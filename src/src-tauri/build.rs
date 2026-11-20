fn main() {
    if std::env::var("CARGO_CFG_TARGET_OS").as_deref() == Ok("macos") {
        cc::Build::new().file("src/tasks/service.m").file("src/tasks/power.m").flag("-fobjc-arc").compile("chatmark_scheduler_service");
        println!("cargo:rustc-link-lib=framework=Foundation");
        println!("cargo:rustc-link-lib=framework=ServiceManagement");
        println!("cargo:rustc-link-lib=framework=IOKit");
        println!("cargo:rustc-link-arg=-Wl,-weak_framework,Network");
        println!("cargo:rerun-if-changed=src/tasks/service.m");
        println!("cargo:rerun-if-changed=src/tasks/power.m");
    }
    tauri_build::build();
}
