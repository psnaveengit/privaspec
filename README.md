<div align="center">

# PrivaSpec

### Fast, Secure, Zero-Cloud Cost AI for Indian MSMEs

A standalone Windows app that runs near-frontier AI models on your own PC with custom speculative decoding optimizations, and includes a built-in evaluation suite that compares local results with ChatGPT, Claude, Gemini and Grok.

[![Live Interactive Web Demo](https://img.shields.io/badge/Live%20Web%20Demo-Open%20in%20Browser-0F766E?style=for-the-badge)](https://psnaveengit.github.io/privaspec/)
[![Download Windows App](https://img.shields.io/badge/Download-PrivaSpec%20v1.0.0-0F2544?style=for-the-badge)](https://github.com/psnaveengit/privaspec/releases/latest)

[![License: MIT](https://img.shields.io/badge/License-MIT-0F2544.svg)](LICENSE)
[![Go 1.22+](https://img.shields.io/badge/Go-1.22%2B-1B3A6B.svg)](https://go.dev/)
[![Windows x64](https://img.shields.io/badge/Windows-x64-254E8C.svg)](https://github.com/psnaveengit/privaspec/releases/latest)
[![Zero-Cloud / DPDP-Ready](https://img.shields.io/badge/Zero--Cloud-DPDP--Ready-0F766E.svg)](#why-privaspec)
[![Release v1.0.0](https://img.shields.io/badge/Release-v1.0.0-B45309.svg)](https://github.com/psnaveengit/privaspec/releases/tag/v1.0.0)

[Live Web Demo](https://psnaveengit.github.io/privaspec/) · [Download](https://github.com/psnaveengit/privaspec/releases/latest) · [Product Tour](#screenshots) · [Why PrivaSpec](#why-privaspec) · [Two Modes](#two-mode-product-experience) · [Architecture](#architecture) · [Use Cases](#10-indian-msme-industry-use-cases) · [Quick Start](#quick-start)

<br/>

<img src="docs/screenshots/01_onboarding.png" alt="PrivaSpec Welcome — Fast, Secure, Zero-Cloud Cost AI for Indian MSMEs" width="100%" />

</div>

---

## Live Interactive Web Demo

**[Open PrivaSpec in Your Browser → https://psnaveengit.github.io/privaspec/](https://psnaveengit.github.io/privaspec/)**

Evaluators, professors, and MSME teams can explore the complete interactive web app directly in any browser with **zero installation** — including the **AI Workspace** (10 Indian MSME tasks), **Explore & ₹ TCO Calculator**, **Cloud Compare** (ChatGPT / Claude / Gemini / Grok rubric scoring), and **Benchmark Lab** running in Demo Mode. To run live local GPU inference on your own PC, download [`PrivaSpec.exe`](https://github.com/psnaveengit/privaspec/releases/latest).

---

## Why PrivaSpec

Local AI used to be too slow for real business workflows, which pushed Indian MSMEs onto costly cloud AI subscriptions. PrivaSpec uses custom speculative decoding optimizations to deliver fast, private local intelligence, so business files never leave the office computer.

| Headline | What it means |
|---|---|
| **95% of Frontier** | Speed match vs. Cloud AI |
| **85% of Frontier** | Intelligence match vs. Cloud AI |
| **₹0 API Fees** | 100% private and on-premise |
| **~90% Less Cost at 2 Years** (~96% over 5 years) | A **~₹1.15 Lakh** one-time office setup serves 25 employees, vs. **~₹12 Lakh** over 2 years (**~₹30 Lakh** over 5 years) of cloud AI subscriptions at ₹2,000 per employee per month |

> These are the project's headline targets. The **Evaluation Suite** records the measured values on your own hardware, so every claim can be checked.

---

## Two-Mode Product Experience

When PrivaSpec starts, a welcome screen offers two modes. You can switch between them anytime from the top bar.

| | **AI Platform** | **Evaluation Suite** |
|---|---|---|
| **Purpose** | Use the private AI assistant live on your own machine | Inspect captured benchmark comparisons or run live tests against cloud AI |
| **Tabs** | **AI Workspace** · **Explore & ₹ TCO Calculator** | **Cloud Compare** · **Benchmark Lab** |
| **Highlights** | ChatGPT-style chat, 10 Indian MSME tasks with ready sample files, Fast Speculative / Standard / Side-by-Side Race modes, live speed and quality stats | **Cloud Compare**: copy a ready prompt, paste a reply from ChatGPT, Claude, Gemini or Grok, and score it. The chat app and model are **auto-detected** from the reply's trailing `[MODEL_META]` line, which is removed before scoring. An **API runner** is also available. **Benchmark Lab**: run all 10 tasks across Standard and Speculative modes automatically |
| **Needs a local GPU?** | Yes, for live local inference | No, for viewing results and scoring pasted cloud replies |
| **Shared** | **Setup & Models**: hardware detection, one-click engine install, model downloads | Same |

---

## Architecture

```mermaid
flowchart LR
    A["Local Browser UI<br/>(embedded Navy and White Mist web app)"] -- "JSON / SSE on 127.0.0.1" --> B["Embedded Go Server<br/>(PrivaSpec.exe, standard library only)"]
    B --> C["Local Speculative Decoding Runtime<br/>(llama.cpp CUDA)"]
    C -- "model answers + timings" --> B
    B --> D["0–100 Deterministic Evaluator<br/>(no LLM judge)"]
    D --> E["Exports<br/>(CSV, JSON, Full Bundle, PNG charts)"]
    F["Cloud Compare<br/>(pasted web-chat replies or API calls)"] --> D
```

| Package | Responsibility |
|---|---|
| `internal/hardware` | CPU / RAM / `nvidia-smi` detection, multi-GPU tensor split |
| `internal/downloader` | Resumable llama.cpp and GGUF model downloads |
| `internal/runner` | llama-server manager, streaming client, cloud API presets |
| `internal/benchmark` | 10 use cases, deterministic scorer, `[MODEL_META]` handling, results store |
| `internal/api` | HTTP / SSE API, platform and evaluation orchestration |
| `internal/brand` | Product name in one place |

---

## 10 Indian MSME Industry Use Cases

All documents are original and synthetic. Every name, GSTIN, PAN and account number is fictitious.

| # | Sector | Task | Output type | Automated checks |
|---|---|---|---|---|
| 1 | Accounting / Distribution | GST Tax Invoice JSON Extraction | JSON | 13 JSON field checks, numeric traceability |
| 2 | Healthcare / Diagnostics | Pathology Lab Report Patient Summary | Text | 11 factual anchors, format and length |
| 3 | Legal / Real Estate | Commercial Office Lease Clause Q&A | Text | 10 factual anchors, format and length |
| 4 | Sales / Finance | B2B GST Overdue Payment Follow-Up Email | Text | 10 factual anchors, format and length |
| 5 | Manufacturing / Supply Chain | Purchase Order vs. Delivery Challan Reconciliation | JSON | 12 JSON field checks, numeric traceability |
| 6 | CA / Tax Advisory | TDS Deduction & Form 16A Compliance Q&A | Text | 11 factual anchors, format and length |
| 7 | E-Commerce / Service | D2C WhatsApp Support Ticket Triage & Reply | JSON | 11 JSON field checks, numeric traceability |
| 8 | Manufacturing | Factory Floor ISO Quality & Safety Audit (CAPA Table) | Table | 15 factual anchors, format and length |
| 9 | HR / Staffing | HR Offer Letter & Policy Clause Verification | JSON | 15 JSON field checks, numeric traceability |
| 10 | Bookkeeping / FinOps | MSME Bank Statement Expense Categorization | JSON | 15 JSON field checks, numeric traceability |

**Deterministic 0–100 scoring (no LLM judge):** JSON validity, key/value checks, numeric accuracy (every number must trace back to the source document), factual anchors, format, conciseness, and penalties for refusals or preambles. Reference answers score 100, which `go test ./...` verifies.

---

## Quick Start

### Option A: Download the Windows app (recommended)

1. Open **[GitHub Releases](https://github.com/psnaveengit/privaspec/releases/latest)** and download **`PrivaSpec.zip`** (or `PrivaSpec.exe` directly).
2. Unzip it and double-click **`PrivaSpec.exe`**. The browser opens `http://127.0.0.1:8765`.
3. If Windows SmartScreen warns about an unsigned app, choose **More info → Run anyway**.

No Python, no Docker and no cloud API keys are needed. Viewing saved results and scoring pasted cloud replies works on any laptop. For live local inference, install the engine and a model from **Setup & Models**.

### Option B: Build from source

Requires [Go 1.22+](https://go.dev/dl/).

```bash
git clone https://github.com/psnaveengit/privaspec.git
cd privaspec
go test ./...
go build -o PrivaSpec.exe .
```

On Windows you can also double-click **`build_windows.bat`**, which runs the tests and builds `PrivaSpec.exe`.

Cross-compile from Linux or macOS:

```bash
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o PrivaSpec.exe .
```

The `bin/`, `models/` and `results/` folders are created next to the exe. Use `--data-dir D:\privaspec` to store them elsewhere. Other flags: `--port` and `--no-browser`.

---

## Recommended Hardware

| Use | Requirement |
|---|---|
| **Evaluation / viewing results**, scoring pasted cloud replies | Any laptop or PC with Windows 10/11 and a modern browser |
| **Live local inference** (AI Workspace, Benchmark Lab) | Windows 10/11 PC · Dedicated NVIDIA graphics card with **12–24 GB memory** (e.g., Dual RTX 3060, 24 GB total) · **16+ GB RAM** |

---

## Screenshots

### 1. Welcome & Two-Mode Onboarding
Choose between **AI Platform** (live private assistant), **Evaluation Suite** (reproducible benchmark & cloud comparison), or jump straight into the **MSME ₹ Savings Calculator**.

![PrivaSpec Onboarding](docs/screenshots/01_onboarding.png)

---

### 2. AI Workspace (Private Speculative Decoding Assistant)
ChatGPT-style local workspace with all **10 Indian MSME tasks** in a clean left sidebar, supporting **Speculative Fast**, **Standard**, and **Side-by-Side Race** modes with live tok/s, speedup, quality score, and VRAM telemetry.

![PrivaSpec AI Workspace](docs/screenshots/02_ai_workspace.png)

---

### 3. Explore — Benefit Charts & Interactive ₹ MSME TCO Calculator
Visual speedup and quality comparisons paired with an interactive 3-year ₹ cost calculator comparing a one-time local office setup against recurring cloud AI seat subscriptions.

![PrivaSpec Explore and TCO](docs/screenshots/03_explore_tco.png)

---

### 4. Evaluation Suite — Cloud Compare (Auto-Detected Model Scoring)
Copy any of the 10 standardized MSME prompts + synthetic business documents directly to ChatGPT, Claude, Gemini, or Grok, paste the reply back, and let PrivaSpec auto-detect the model metadata and score it on the exact same 0–100 deterministic rubric.

![PrivaSpec Cloud Compare](docs/screenshots/04_cloud_compare.png)

---

### 5. Evaluation Suite — Automated 10-Task Benchmark Lab
Run all 10 MSME tasks across Standard and Speculative decoding modes in one click, inspect captured results side by side, and export CSV, JSON, or full report bundles.

![PrivaSpec Benchmark Lab](docs/screenshots/05_benchmark_lab.png)

---

## Academic Attribution

> | | |
> |---|---|
> | **Student** | **NAVEEN P S** |
> | **Enrollment No.** | **A22632825000120** |
> | **Programme** | **M.Sc. in Data Science · Amity University Jaipur · Minor Project** |

---

## License & Third-Party Notices

PrivaSpec is released under the **MIT License**. See [LICENSE](LICENSE).

No third-party code, binaries or model weights are bundled. llama.cpp (MIT) and the Qwen model weights (Apache-2.0) are downloaded at runtime by the user. Details are in [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md).
