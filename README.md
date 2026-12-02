<div align="center">

<img src="https://raw.githubusercontent.com/hbehrad/hedra-panel/main/media/hedra-logo.png" alt="HEDRA Panel" width="720" />

### HEDRA Panel

**پنل مدیریت Xray با قابلیت ضریب ترافیک، گروه‌های اینباند، ریسلر و گزارش مصرف**

[English](#-english) | [فارسی](#-فارسی)

</div>

---

# 🇬🇧 English

### Overview

**HEDRA Panel** is a fork of [3x-ui](https://github.com/MHSanaei/3x-ui) built for VPN resellers and panel operators who need traffic accounting control beyond what stock 3x-ui offers. It adds five production-grade features on top of the original panel:

| Feature | What it does |
|---|---|
| **Traffic Multiplier** | Per-inbound coefficient (`trafficRatio`) that scales how much quota a client is charged. `2.0` = 1 GB counts as 2 GB; `0.5` = 1 GB counts as 500 MB. Raw Xray counters stay untouched. |
| **Inbound Groups** | Group inbounds and assign them to clients as a unit. Adding/removing an inbound from a group propagates to every linked client (strict sync). |
| **Resellers** | Restricted admin accounts bound to specific inbound groups. A reseller only sees and manages the clients of its own groups. |
| **Activity Log & Reports** | Audit trail of every client create/update/delete, plus a per-group traffic report (upload / download / quota usage / depleted counts). |
| **Telegram Shop** | Integrated Go bot for plan purchases and renewals, card-receipt approval, admin-managed wallets, and direct reseller discount percentages. No PHP or second bot. |

### Use Case: the Iran Tunnel Problem

You give every user 8 inbounds under one shared 100 GB quota. Seven are cheap direct routes; one is an Iran tunnel that costs 2× bandwidth.

- Direct inbounds → multiplier `1.0`
- Tunnel inbound → multiplier `2.0`

A client moves 20 GB on direct routes and 20 GB through the tunnel. Total real traffic is 40 GB, but the billed quota is **20 + 40 = 60 GB** — exactly reflecting your real cost. When billed usage reaches 100 GB, the client is disabled across **all** inbounds.

### Install

```bash
curl -sL https://raw.githubusercontent.com/hbehrad/hedra-panel/main/install.sh | bash
```

The installer downloads the pre-built binary, backs up your current binary + database + service file, installs the Xray core and geo files, and starts the service.

Releases are kept permanently. To install a specific previous version, pass its tag to the current installer:

```bash
bash <(curl -Ls https://raw.githubusercontent.com/hbehrad/hedra-panel/main/install.sh) v3.12.0
```

Without a tag, the latest stable release is installed. Existing databases and settings are preserved when changing versions.

### Manual Build

```bash
git clone https://github.com/hbehrad/hedra-panel.git
cd hedra-panel

# frontend
cd frontend && npm ci && npm run build

# backend
cd .. && CGO_ENABLED=1 go build -ldflags "-w -s" -o x-ui main.go
```

### Usage

1. **Traffic multiplier** — Inbounds → Edit any inbound → **Basic** tab → `Traffic multiplier`
2. **Inbound Groups** — sidebar → `Groups` → **Inbound groups** button → create a group, add/remove its inbounds. Inbound groups have no page of their own; they organize the inbounds a client gets
3. **Client with a group** — Clients → Add Client → **Inbound group** dropdown above the inbound picker → every inbound in the group is added automatically
4. **Resellers** — sidebar → `Resellers` → create a reseller, assign groups. The reseller logs in from the same page via the **Reseller Login** toggle and sees only its own groups, clients and reports
5. **Reports** — sidebar → `Group Traffic Report` (per-group usage) and `Activity Log` (who did what, when)
6. **Telegram Shop** — enable the existing bot in `Settings → Telegram`, then open `Telegram Shop` to configure card details and plans. Set each reseller's Telegram user ID and direct-purchase discount in `Resellers`; customers use the same bot to buy or renew.

### Tech Stack

- Backend: Go 1.22+, Gin, GORM (SQLite / PostgreSQL)
- Frontend: React 18, Vite, Ant Design 6, React Hook Form + Zod
- Core: Xray-core (fetched automatically)

### Credits

Based on [MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui) v3.12.0 — the traffic-multiplier feature implements the design from [issue #5791](https://github.com/MHSanaei/3x-ui/issues/5791).

### License

Same as upstream: **MIT**

---

# 🇮🇷 فارسی

### بررسی کلی

**پنل HEDRA** یک فورک از [3x-ui](https://github.com/MHSanaei/3x-ui) است که برای ریسلرها و اپراتورهای پنل ساخته شده و پنج قابلیت تولیدی روی پنل اصلی اضافه می‌کند:

| قابلیت | کار ما |
|---|---|
| **ضریب ترافیک** | ضریب اختصاصی برای هر اینباند (`trafficRatio`) که مقدار کسر شده از سهمیه کلاینت را ضرب می‌کند. `۲` یعنی ۱ گیگ = ۲ گیگ کسر؛ `۰.۵` یعنی ۱ گیگ = ۵۰۰ مگ. شمارنده‌های خام Xray دست‌نخورده می‌مانند. |
| **گروه‌های اینباند** | اینباندها را گروه‌بندی کن و به‌صورت یکجا به کلاینتها اختصاص بده. افزودن/حذف اینباند از گروه روی همه کلاینتهای متصل اعمال میشود (سینک سختگیرانه). |
| **ریسلر** | اکانتهای ادمین محدود، متصل به گروههای اینباند مشخص. ریسلر فقط کلاینتهای گروههای خودش را میبیند و مدیریت میشود. |
| **لاگ فعالیت و گزارش** | ثبت کامل ساخت/ویرایش/حذف کلاینت + گزارش مصرف بهتفکیک گروه (آپلود / دانلود / مصرف سهمیه / تعداد تمامشده). |
| **فروشگاه تلگرام** | ربات یکپارچه Go برای خرید و تمدید پلن، تأیید رسید کارت‌به‌کارت، کیف پول با شارژ ادمین و تخفیف درصدی برای خرید مستقیم reseller؛ بدون PHP و ربات دوم. |

### نصب

```bash
curl -sL https://raw.githubusercontent.com/hbehrad/hedra-panel/main/install.sh | bash
```

اسکریپت نصب، باینری آماده را دانلود میکند، از باینری و دیتابیس و سرویس فعلی شما بکاپ میگیرد، Xray core و فایلهای geo را نصب و سرویس را استارت میکند.

ریلیزهای قبلی حذف نمی‌شوند. برای نصب یک نسخه مشخص، تگ آن را به نصب‌کننده فعلی بدهید:

```bash
bash <(curl -Ls https://raw.githubusercontent.com/hbehrad/hedra-panel/main/install.sh) v3.12.0
```

بدون تگ، آخرین نسخه پایدار نصب می‌شود. هنگام تعویض نسخه، دیتابیس و تنظیمات فعلی حفظ می‌شوند.

### بیلد دستی

```bash
git clone https://github.com/hbehrad/hedra-panel.git
cd hedra-panel
cd frontend && npm ci && npm run build
cd .. && CGO_ENABLED=1 go build -ldflags "-w -s" -o x-ui main.go
```

### نحوه استفاده

۱. **ضریب ترافیک** — اینباندها → ویرایش → تب **Basic** → «ضریب ترافیک»
۲. **گروههای اینباند** — منوی کناری → `Groups` → دکمه **«گروههای اینباند»** → ساخت گروه و افزودن/حذف اینباند. گروه اینباند صفحه جدا ندارد؛ فقط اینباندهایی که یک کلاینت میگیرد را سازماندهی میکند
۳. **ساخت کلاینت با گروه** — کلاینتها → افزودن کلاینت → دراپداون **«گروه اینباند»** بالای سلکتور اینباند → همه اینباندهای گروه خودکار اضافه میشوند
۴. **ریسلر** — منوی کناری → `Resellers` → ساخت ریسلر و تخصیص گروه. ریسلر از دکمه **«ورود ریسلر»** در همان صفحه لاگین وارد میشود و فقط گروهها، کلاینتها و گزارشهای خودش را میبیند
۵. **گزارش** — منوی کناری → `Group Traffic Report` (مصرف هر گروه) و `Activity Log` (چه کاری، چه زمانی)
۶. **فروشگاه تلگرام** — ربات فعلی را از `Settings → Telegram` فعال کنید و در صفحه `Telegram Shop` اطلاعات کارت و پلن‌ها را تنظیم کنید. Telegram ID و درصد تخفیف خرید مستقیم هر reseller در صفحه `Resellers` تعیین می‌شود؛ مشتریان با همان ربات خرید و تمدید می‌کنند.

---

<div align="center">

**HEDRA Panel** · Based on [MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui) · MIT License

</div>