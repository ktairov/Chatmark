fn main() {
    let args: Vec<String> = std::env::args().skip(1).collect();
    if !args.is_empty() {
        if let Err(error) = chatmark_lib::run_cli(&args) {
            eprintln!("{error}");
            std::process::exit(1);
        }
        return;
    }
    chatmark_lib::run();
}
