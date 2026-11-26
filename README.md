# 3x-ui Traffic Multiplier / ۳x-ui ضریب ترافیک

[English](#english) | [فارسی](#فارسی)

---

## English

### Overview
Fork of [MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui) with **per-inbound traffic multiplier** support.

This feature allows you to assign a traffic multiplier (coefficient) to each inbound. Traffic passing through that inbound will be multiplied by the coefficient when charging against the client's quota, while raw Xray counters remain unchanged.

### Use Case
You give each user multiple inbounds under one shared quota (e.g., 100 GB). One inbound routes through an Iran tunnel server costing 2× bandwidth. Set its multiplier to `2.0` so 1 GB used = 2 GB deducted from quota.

| Inbound | Multiplier | Real Traffic | Quota Charged |
|---------|------------|--------------|---------------|
| Normal  | 1.0        | 20 GB        | 20 GB         |
| Tunnel  | 2.0        | 20 GB        | 40 GB         |
| **Total** | —        | **40 GB**    | **60 GB**     |

When weighted quota reaches the limit (100 GB), the client is disabled across **all** inbounds.

### Features
- **Per-inbound multiplier** (`trafficRatio`) — default `1.0` (no change)
- Supports decimals: `0.5`, `1.5`, `2.0`, `3.0`, etc.
- Only affects **quota accounting** — raw Xray `up`/`down` counters unchanged
- Multi-inbound clients: lowest inbound ID's multiplier wins (deterministic)
- Works with multi-node (master/sub-node) sync
- Database migration auto-backfills existing rows to `1.0`
- UI field in Inbound → Basic tab → "Traffic multiplier"
- 14 languages including Persian

### Quick Install (Auto)
```bash
curl -sL https://raw.githubusercontent.com/hbehrad/3x-ui-trafic-multiplier/main/install.sh | bash
```

### Manual Build
```bash
# 1. Clone
git clone https://github.com/hbehrad/3x-ui-trafic-multiplier.git
cd 3x-ui-trafic-multiplier

# 2. Build frontend
cd frontend && npm ci && npm run build

# 3. Build backend
cd .. && CGO_ENABLED=1 go build -ldflags "-w -s" -o x-ui main.go

# 4. Install (backup first!)
cp x-ui /usr/local/x-ui/x-ui
systemctl restart x-ui
```

### Usage
1. Login to panel
2. **Inbounds** → Edit any inbound
3. **Basic** tab → **Traffic multiplier** field
4. Enter value (e.g., `2` for 2×, `0.5` for half)
5. Save

### Configuration
- Column: `inbounds.traffic_ratio` (NUMERIC, default `1`)
- Invalid values (≤0, NaN, Inf) → normalized to `1`
- Existing rows auto-migrated on panel start

### Backups
Auto-installer backs up:
- Binary: `/usr/local/x-ui/x-ui.bak.<timestamp>`
- Database: `/etc/x-ui/x-ui.db.bak.<timestamp>` (or PostgreSQL dump)

### Credits
Based on [MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui) v3.11.0  
Feature implementation per [issue #5791](https://github.com/MHSanaei/3x-ui/issues/5791)

---

## فارسی

### بررسی کلی
فورك از [MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui) با پشتیبانی از **ضریب ترافیک برای هر اینباند**.

این قابلیت به شما اجازه می‌دهد برای هر اینباند یک ضریب (مضرب) ترافیک تعریف کنید. ترافیک عبوری از آن اینباند در محاسبه سهمیه (quota) کلاینت در آن ضریب ضرب می‌شود، در حالی که شمارنده‌های خام Xray تغییری نمی‌کنند.

### موارد کاربرد
شما به هر کاربر چند اینباند تحت یک سهمیه مشترک می‌دهید (مثلاً ۱۰۰ گیگابایت). یکی از اینباندها از طریق تونل ایران عبور می‌کند که ۲ برابر پهنای باند مصرف می‌کند. ضریب آن را روی `2.0` بگذارید تا هر ۱ گیگ مصرف = ۲ گیگ از سهمیه کسر شود.

| اینباند | ضریب | ترافیک واقعی | سهمیه کسر شده |
|---------|-------|--------------|----------------|
| معمولی  | ۱.۰   | ۲۰ گیگ       | ۲۰ گیگ         |
| تونل    | ۲.۰   | ۲۰ گیگ       | ۴۰ گیگ         |
| **مجموع** | —    | **۴۰ گیگ**    | **۶۰ گیگ**      |

وقتی سهمیه وزنی به حد (۱۰۰ گیگ) برسد، کلاینت در **تمام** اینباندها غیرفعال می‌شود.

### امکانات
- **ضریب برای هر اینباند** (`trafficRatio`) — پیش‌فرض `1.0` (بدون تغییر)
- پشتیبانی از اعشار: `0.5`، `1.5`، `2.0`، `3.0` و...
- فقط روی **محاسبه سهمیه** اثر می‌گذارد — شمارنده‌های خام Xray (`up`/`down`) تغییر نمی‌کنند
- کلاینت‌های چند اینباندی: ضریب اینباند با ID کمتر اعمال می‌شود (قطعی)
- سازگار با سینک چندنودی (مستر/سب-نود)
- میگریشن خودکار دیتابیس: ردیف‌های موجود به `1.0` تنظیم می‌شوند
- فیلد در پنل: اینباند → ویرایش → تب Basic → «ضریب ترافیک»
- ۱۴ زبان شامل فارسی

### نصب خودکار (یک خط)
```bash
curl -sL https://raw.githubusercontent.com/hbehrad/3x-ui-trafic-multiplier/main/install.sh | bash
```

### نصب دستی
```bash
# ۱. کلون
git clone https://github.com/hbehrad/3x-ui-trafic-multiplier.git
cd 3x-ui-trafic-multiplier

# ۲. بیلد فرانت‌اند
cd frontend && npm ci && npm run build

# ۳. بیلد بک‌اند
cd .. && CGO_ENABLED=1 go build -ldflags "-w -s" -o x-ui main.go

# ۴. نصب (اول بکاپ بگیرید!)
cp x-ui /usr/local/x-ui/x-ui
systemctl restart x-ui
```

### نحوه استفاده
۱. به پنل لاگین کنید  
۲. **اینباندها** → ویرایش اینباند مورد نظر  
۳. تب **Basic** → فیلد **ضریب ترافیک**  
۴. مقدار دلخواه را وارد کنید (مثلا `2` برای دو برابر، `0.5` برای نصف)  
۵. ذخیره کنید

### تنظیمات فنی
- ستون: `inbounds.traffic_ratio` (NUMERIC، پیش‌فرض `1`)
- مقادیر نامعتبر (≤۰، NaN، Inf) → به `1` نرمال می‌شوند
- ردیف‌های موجود در استارتاپ پنل به `1.0` میگریت می‌شوند

### بکاپ‌ها
اسکریپت نصب به‌صورت خودکار بکاپ می‌گیرد:
- باینری: `/usr/local/x-ui/x-ui.bak.<timestamp>`
- دیتابیس: `/etc/x-ui/x-ui.db.bak.<timestamp>` (یا دیتابیس PostgreSQL)

### اعتبارات
بر پایه [MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui) نسخه v3.11.0  
پیاده‌سازی بر اساس [issue #5791](https://github.com/MHSanaei/3x-ui/issues/5791)

---

### License / مجوز
Same as upstream: MIT / همان مجوز آپ‌استریم: MIT