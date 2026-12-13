# Third-Party Components & Licenses

PrivaSpec itself is MIT-licensed (© 2026 Naveen P S, see [LICENSE](LICENSE)).
**No third-party code, binaries or model weights are bundled in this repository or in `PrivaSpec.exe`.**
The components below are either part of the Go toolchain or are downloaded/loaded at runtime by the user, and remain under their own licenses.

| Component | License | Owner | How it is used |
|---|---|---|---|
| Go Standard Library | BSD-3-Clause | The Go Authors | Compiled into the executable (zero third-party Go modules). |
| llama.cpp (`llama-server`) | MIT | ggml-org and contributors | Downloaded at runtime from GitHub Releases (https://github.com/ggml-org/llama.cpp/releases) into `./bin/`. Not bundled. Windows CUDA builds also download NVIDIA's `cudart` runtime archive published alongside the release (NVIDIA CUDA EULA). |
| Qwen4-35B-A3B GGUF weights (QUASAR-QAT, ggml-org conversions) | Apache-2.0 | Alibaba Qwen team; quantized by QUASAR-QAT / ggml-org | Downloaded at runtime from Hugging Face into `./models/`. Not bundled. |
| Qwen3.8-27B GGUF weights (Unsloth UD quant) | Apache-2.0 | Alibaba Qwen team; quantized by Unsloth | Downloaded at runtime from Hugging Face. Not bundled. |
| Qwen3.5-9B / 4B / 0.8B GGUF weights, Qwen3.5-4B→Qwen3.8-27B draft (bartowski) | Apache-2.0 | Alibaba Qwen team; quantized by Unsloth / ggml-org / bartowski | Downloaded at runtime from Hugging Face. Not bundled. |
| Chart.js 4.6.3 | MIT | Chart.js contributors | Loaded in the browser from the jsDelivr CDN. When offline the app uses its own built-in SVG charts. |
| Cloud LLM APIs (OpenAI, OpenRouter, Google Gemini, Anthropic) | Provider terms of service | Respective providers | Optional; called only with the user's own API key, which is kept in memory and never written to disk. |

Custom models added by the user keep the license stated on their own model card — check it before redistribution.

All 10 MSME benchmark documents in `data/use_cases.json` are 100% original synthetic data written for this project (MIT). Every name, GSTIN, PAN, TAN, Udyam number, bank account and phone number is fictitious.
