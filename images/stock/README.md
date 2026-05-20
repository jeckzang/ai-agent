# Stock Analysis Docker Image

用于 ai-agent 股票分析任务的容器镜像。

## 构建

```bash
cd images/stock
docker build -t ai-agent-stock:latest .
```

## 包含的工具

### Python 数据分析

- **akshare** — A 股/港股/美股数据获取（免费、无需 Token）
- **pandas** — 数据处理分析
- **numpy** — 数值计算
- **ta-lib** — 技术指标（MACD、RSI、KDJ、布林带等 120+ 指标）
- **mplfinance** — K 线图生成
- **matplotlib** — 通用绑图
- **openpyxl** — Excel 读写
- **beautifulsoup4 + lxml** — 网页解析

### 浏览器自动化

- **agent-browser** — AI Agent 专用浏览器控制（基于 Playwright）

### CLI 工具

- **curl / wget** — HTTP 请求
- **jq** — JSON 处理
- **csvkit** — CSV 处理（csvlook, csvstat, csvgrep 等）

## 使用

修改 `~/.ai-agent/config.yaml`：

```yaml
docker:
  image: "ai-agent-stock:latest"
```

## 示例用法

```bash
# 获取 CPO 概念板块股票列表
python3 -c "
import akshare as ak
df = ak.stock_board_concept_cons_em(symbol='CPO')
print(df[['代码','名称','最新价','涨跌幅']].to_string())
"

# 获取个股日 K 线
python3 -c "
import akshare as ak
df = ak.stock_zh_a_hist(symbol='002929', period='daily', adjust='qfq')
print(df.tail(10).to_string())
"

# 计算 MACD 指标
python3 -c "
import akshare as ak
import talib
import numpy as np
df = ak.stock_zh_a_hist(symbol='002929', period='daily', adjust='qfq')
close = df['收盘'].values.astype(float)
macd, signal, hist = talib.MACD(close)
df['MACD'] = macd
df['Signal'] = signal
print(df[['日期','收盘','MACD','Signal']].tail(10).to_string())
"

# 浏览器获取实时信息
agent-browser open https://finance.sina.com.cn
agent-browser snapshot -i
```
