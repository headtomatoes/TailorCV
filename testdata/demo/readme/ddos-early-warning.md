# 🛡️ DDoS Early Warning & Mitigation System

[![Go Version](https://img.shields.io/badge/Go-1.25%2B-00ADD8?style=flat-square&logo=go)](https://golang.org)
[![eBPF](https://img.shields.io/badge/Kernel-eBPF%20%2F%20XDP-orange?style=flat-square&logo=linux)](https://ebpf.io)
[![ONNX](https://img.shields.io/badge/ML%20Engine-XGBoost%20ONNX-blueviolet?style=flat-square&logo=onnx)](https://onnx.ai)
[![License](https://img.shields.io/badge/License-GPL--2.0-yellow?style=flat-square)](https://www.gnu.org/licenses/gpl-2.0.html)

A state-of-the-art hybrid framework combining **kernel-level packet interception (eBPF/XDP)** with a high-precision **offline-trained XGBoost ONNX** machine learning classifier. This system offers real-time L3/L4 volumetric threat warning and hardware-rate mitigation for production networks.

---

## 🌟 Key Capabilities

*   **⚡ Hardware-Rate Mitigation:** Malicious source IPs are blacklisted directly at the NIC using `XDP_DROP` before entering the Linux kernel network stack, avoiding expensive context switching and kernel overhead.
*   **⏱️ Low-Latency Inference:** A lightweight Go controller polls eBPF maps every 200ms, maps raw network metrics into a 34-feature vector, and executes XGBoost classification via ONNX Runtime in **< 0.6 ms** latency.
*   **🎯 High-Precision ML:** The XGBoost model is trained on the comprehensive **CIC-DDoS2019** dataset to accurately identify 19 distinct traffic behaviors (including SYN, UDP, and ICMP floods) while preserving legitimate traffic.
*   **📊 Premium Real-time Observability:** Features a fully integrated web telemetry dashboard (SSE-driven) alongside a complete Promtail + Loki + Grafana stack for live traffic analysis and ML explainability.

---

## 🏗️ System Architecture & Data Flow

The system employs a **two-stage hybrid design**:
1.  **Keep eBPF Dumb:** The kernel program ([xdp_prog.c](file:///home/anhne/ddos-early-warning/xdp/xdp_prog.c)) operates within the NIC driver queues, tracking packet rate metrics and dropping blacklisted flows instantly.
2.  **Keep Go Smart:** The Go Control Plane ([main.go](file:///home/anhne/ddos-early-warning/controller/main.go)) processes flow features, performs low-latency ONNX inference, and dynamically updates the kernel blacklist.

```mermaid
flowchart TD
    subgraph Network_Interface [Network Interface Card - NIC]
        Ingress[Incoming Packet] --> XDP{eBPF/XDP Parser}
        XDP -->|IP in drop_map| Drop[🚫 XDP_DROP - Packet Dropped]
        XDP -->|IP not in drop_map| Stats[Update flow_map Counters]
        Stats --> Pass[🟢 XDP_PASS - Forward to OS]
    end

    subgraph Kernel_Space [Kernel Space]
        flow_map[(BPF_MAP_TYPE_LRU_HASH\nflow_map)]
        drop_map[(BPF_MAP_TYPE_HASH\ndrop_map)]
    end

    Stats -.->|Update| flow_map
    drop_map -.->|Check| XDP

    subgraph User_Space [User Space - Go Control Plane]
        Controller[Go Controller\ncontroller/main.go]
        ONNX[ONNX Inference Engine\nxgb_final.onnx]
        Telemetry[Telemetry Writer\nddos-telemetry.json]
    end

    Controller -->|1. Polls every 200ms| flow_map
    Controller -->|2. Engineers 34 Features| ONNX
    ONNX -->|3. Score > 0.2| Controller
    Controller -->|4. Blacklist IP| drop_map
    Controller -->|5. Log Events| Telemetry

    subgraph Observability_Stack [Observability & Dashboard]
        WebDashboard[Go GIN Web Dashboard\nwebapp/main.go]
        Grafana[Grafana Visualization]
        Promtail[Promtail / Loki Pipeline]
    end

    Telemetry -.->|SSE Stream| WebDashboard
    Telemetry -.->|Scraped by| Promtail
    Promtail -.-> Loki[Loki Server] -.-> Grafana
```

---

## 📁 Repository Structure

*   [**`/xdp`**](file:///home/anhne/ddos-early-warning/xdp) - eBPF/XDP C program for NIC-level packet inspection, counter-tracking, and high-performance packet dropping.
    *   [xdp_prog.c](file:///home/anhne/ddos-early-warning/xdp/xdp_prog.c): Core kernel entry point and TCP flag parsing.
*   [**`/controller`**](file:///home/anhne/ddos-early-warning/controller) - The Go Control Plane linking the eBPF maps to the ONNX model.
    *   [main.go](file:///home/anhne/ddos-early-warning/controller/main.go): Resolves paths, initializes ONNX Runtime, loads/attaches XDP, runs the inference loop, and appends JSON telemetry logs.
*   [**`/ml`**](file:///home/anhne/ddos-early-warning/ml) - Python ML pipeline for model training, optimization, threshold tuning, and exporting.
    *   [02_preprocess.py](file:///home/anhne/ddos-early-warning/ml/02_preprocess.py): Handles high-performance chunked preprocessing, stratified splitting, and median imputations.
    *   [06_train_final.py](file:///home/anhne/ddos-early-warning/ml/06_train_final.py): Train final XGBoost model.
    *   [07_threshold.py](file:///home/anhne/ddos-early-warning/ml/07_threshold.py): Optimize threshold parameters.
    *   [08_onnx_export.py](file:///home/anhne/ddos-early-warning/ml/08_onnx_export.py): Export compiled XGBoost model to `.onnx`.
*   [**`/webapp`**](file:///home/anhne/ddos-early-warning/webapp) - Live interactive GIN web application featuring SSE-powered telemetry and ML explainability.
*   [**`/configs`**](file:///home/anhne/ddos-early-warning/configs) - Promtail agent configuration templates and Grafana dashboards.
*   [**`/scripts`** & **`/test_data`**](file:///home/anhne/ddos-early-warning/scripts) - SYN flood generator scripts and benchmark capture files.
*   [**`/docs`**](file:///home/anhne/ddos-early-warning/docs) - Academic thesis chapters, master guides, validation reports, and limitations.

---

## 🚀 Getting Started

### 1. Launch the Live Web Dashboard (Quick Demo)
The interactive showcase serves as a complete presentation tool, featuring pre-loaded simulated telemetry, a live mock attack console, and a model explainability center.
```bash
cd webapp
go run main.go
```
Open **[http://localhost:8080](http://localhost:8080)** in your browser. From here, you can:
*   View live simulated network stats (CPU, Bandwidth, Blacklist sizes).
*   Trigger a mock SYN flood burst using the **Mock Attack Controls** to see real-time detection and mitigation.
*   Inspect the XGBoost confidence bounds, decision boundary scatter plots, and feature contributions in the **ML Explainability** tab.

### 2. Run the Production Go Controller (Linux eBPF Environment)
To compile the eBPF kernel program, load it into the kernel, attach it to a physical/virtual network interface, and perform live inference:
```bash
cd controller
# Ensure ONNX Runtime dependencies and sudo privileges are met
sudo go run main.go
```
*Note: This requires a Linux kernel supporting eBPF (5.4+) and `sudo` capabilities to load maps and attach XDP to your specified interface (default `ens160`, customisable via `IFACE` environment variable).*

### 3. Re-train the Machine Learning Pipeline
To explore or modify the data science workflow:
```bash
cd ml
# Setup virtual environment and dependencies
source venv/bin/activate
python3 run_pipeline.py
```
This runs the full preprocessing, training, confidence search, and ONNX export sequence, yielding a new `xgboost_final.onnx` optimized for production deployment.

---

## 📊 Benchmarking & Performance Results

Simulated holdout evaluations were conducted across 30 distinct trials representing **100 Mbps** and **500 Mbps** volumetric SYN flood loads.

| Bandwidth | Trials | p50 Inference Latency | p95 Inference Latency | p99 Inference Latency | Controller CPU Overhead |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **100 Mbps** | 15 | **0.268 ms** | **0.386 ms** | **0.397 ms** | ~13.6% |
| **500 Mbps** | 15 | **0.569 ms** | **0.688 ms** | **0.698 ms** | ~38.9% |

### Grafana Telemetry Integration
The Go controller appends every mitigation decision and model latency event to [ddos-telemetry.json](file:///home/anhne/ddos-early-warning/ddos-telemetry.json).
1.  Launch Promtail to scrape the log:
    ```bash
    promtail -config.file=configs/grafana/promtail-local-config.yaml
    ```
2.  Import `configs/grafana/dashboard.json` into Grafana to observe:
    *   **Attack Score Series:** Live scrolling timeline of classification confidence.
    *   **Latency Histogram (ms):** Detailed distribution of model inference time.
    *   **Blacklist Size:** Dynamic counts of active mitigated hardware IPs.

---

## 🎓 Thesis Defense Preparation: Resolving Prototype Limitations

We have addressed the critical pre-thesis architectural limitations through robust production-ready designs:

1.  **⚡ High-Speed Bottlenecks (200ms Lag):**
    *   *Pre-Thesis:* A periodic 200ms polling cycle introduced a detection gap and consumed ~39% CPU at 500 Mbps.
    *   *Resolution:* Transition to a **Hybrid Polling-Interrupt Model**. eBPF monitors packet rates using kernel timestamps; if a rate spike is detected, it triggers a kernel-to-userspace event via `BPF_MAP_TYPE_RINGBUF` to instantly wake up the Go controller inline, reducing detection lag to microsecond scale.
2.  **🛡️ ACK Spoofing Evasion Resilience:**
    *   *Pre-Thesis:* XGBoost tree relies heavily on SYN/ACK flag counts; attackers could spoof ACK flags to bypass the threshold.
    *   *Resolution:* Implement **Egress Connection Tracking**. By attaching a secondary eBPF helper program to the egress interface (e.g., `TC EGRESS`), the system captures outbound server `SYN-ACK`s to populate a shared `conntrack_map`, establishing stateful verification.
3.  **🧩 Multi-class Complexity Reduction:**
    *   *Pre-Thesis:* Executing a massive 19-class XGBoost model is computationally heavy when XDP only requires a binary block/pass decision.
    *   *Resolution:* Deploy a **Dual-Stage ML Pipeline**. The active controller path uses a highly optimized, lightweight binary ONNX model to make instant block decisions. The heavier multi-class classifier runs asynchronously in a low-priority background thread solely for logging and analytics.
4.  **📈 Dynamic Threshold Sensitivity:**
    *   *Pre-Thesis:* Operational threshold had to be manually changed to prevent false alerts.
    *   *Resolution:* Implement **Dynamic Threshold Adjustment**. The Go controller tracks an Exponential Moving Average (EMA) of network baseline attack scores. The operational drop threshold dynamically updates to *N* standard deviations above the baseline, adapting automatically to network state changes.
5.  **🌐 Unified IPv6 Support:**
    *   *Pre-Thesis:* flow_map was limited to 32-bit IPv4 keys.
    *   *Resolution:* Transitioned to a **Unified 128-bit `flow_map`** using `struct in6_addr`. IPv4 addresses are mapped directly into IPv4-mapped IPv6 space (`::ffff:x.x.x.x`), supporting full dual-stack operations without maintaining redundant packet parsers.
