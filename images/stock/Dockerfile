FROM ubuntu:24.04

ENV DEBIAN_FRONTEND=noninteractive
ENV PYTHONUNBUFFERED=1

# 系统基础工具
RUN apt-get update && apt-get install -y \
    curl \
    wget \
    jq \
    csvkit \
    git \
    python3 \
    python3-pip \
    python3-venv \
    nodejs \
    npm \
    # ta-lib C 库依赖
    build-essential \
    && rm -rf /var/lib/apt/lists/*

# 安装 ta-lib C 库（Python ta-lib 依赖）
RUN curl -sSL https://github.com/ta-lib/ta-lib/releases/download/v0.6.4/ta-lib-0.6.4-src.tar.gz | tar xz -C /tmp \
    && cd /tmp/ta-lib-0.6.4 \
    && ./configure --prefix=/usr/local \
    && make -j$(nproc) \
    && make install \
    && ldconfig \
    && rm -rf /tmp/ta-lib-0.6.4

# Python 股票分析工具
RUN pip3 install --break-system-packages --no-cache-dir \
    akshare \
    pandas \
    numpy \
    ta-lib \
    mplfinance \
    matplotlib \
    openpyxl \
    requests \
    beautifulsoup4 \
    lxml

# agent-browser + Chromium（支持 ARM64/AMD64）
# 使用 Playwright 安装 Chromium（官方支持 ARM64），然后配置 agent-browser 使用它
RUN npm install -g agent-browser \
    && npx playwright install --with-deps chromium \
    && CHROMIUM_PATH=$(find /root/.cache/ms-playwright -name "chrome" -type f | head -1) \
    && echo "Chromium installed at: $CHROMIUM_PATH" \
    && ln -sf "$CHROMIUM_PATH" /usr/local/bin/chromium

# 配置 agent-browser 使用 Playwright 的 Chromium
ENV AGENT_BROWSER_EXECUTABLE_PATH=/usr/local/bin/chromium

WORKDIR /workspace
CMD ["sleep", "infinity"]
