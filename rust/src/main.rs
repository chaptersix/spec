use serde::Deserialize;
use serde_json::{json, value::RawValue, Value};
use std::io::{self, BufRead, Read, Write};
use temporal_schedule_spec::{timestamp, CompileOptions, Plan};

#[derive(Deserialize)]
struct Request<'a> {
    #[serde(borrow)]
    spec: &'a RawValue,
    after: String,
    #[serde(default)]
    seed: String,
    count: usize,
}
fn error(code: &str, msg: impl ToString) -> Value {
    json!({"code":code,"error":msg.to_string()})
}
fn preview(raw: &str, options: CompileOptions) -> Result<Value, Value> {
    let req: Request = serde_json::from_str(raw).map_err(|e| error("invalid_request", e))?;
    if !(1..=100).contains(&req.count) {
        return Err(error("invalid_request", "count outside 1..100"));
    }
    let t = timestamp(&req.after).map_err(|e| error("invalid_request", e))?;
    let plan =
        Plan::compile_with_options(req.spec.get(), options).map_err(|e| error(e.code(), e))?;
    let out = plan
        .preview(t, &req.seed, req.count)
        .map_err(|e| error(e.code(), e))?;
    Ok(json!(out))
}
fn verify(args: &[String], options: CompileOptions) -> Result<(), Value> {
    let after = match args {
        [] => None,
        [flag, value] if flag == "--after" => {
            Some(timestamp(value).map_err(|e| error("invalid_request", e))?)
        }
        _ => {
            return Err(error(
                "invalid_request",
                "verify [--portable] [--after RFC3339]",
            ))
        }
    };
    let mut raw = String::new();
    io::stdin()
        .read_to_string(&mut raw)
        .map_err(|e| error("invalid_request", e))?;
    let plan = Plan::compile_with_options(&raw, options).map_err(|e| error(e.code(), e))?;
    if let Some(t) = after {
        plan.verify_after(t).map_err(|e| error(e.code(), e))?;
    }
    io::stdout()
        .write_all(plan.source().as_bytes())
        .map_err(|e| error("invalid_request", e))
}
fn main() {
    let args: Vec<_> = std::env::args().skip(1).collect();
    let (verify_mode, flags) = match args.split_first() {
        Some((command, rest)) if command == "verify" => (true, rest),
        Some((command, [])) if command == "tzdb" => {
            println!("{}", tzdb::VERSION);
            return;
        }
        _ => (false, args.as_slice()),
    };
    let portable = flags.first().is_some_and(|flag| flag == "--portable");
    let options = CompileOptions {
        portable_zones: portable,
        ..Default::default()
    };
    let rest = &flags[usize::from(portable)..];
    if verify_mode {
        if let Err(e) = verify(rest, options) {
            eprintln!("{e}");
            std::process::exit(1);
        }
    } else if rest.is_empty() {
        for line in io::stdin().lock().lines().map_while(Result::ok) {
            println!("{}", preview(&line, options).unwrap_or_else(|e| e))
        }
    } else {
        eprintln!(
            "{}",
            error("invalid_request", "expected [--portable], verify or tzdb")
        );
        std::process::exit(2);
    }
}
