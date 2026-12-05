import 'package:flutter/material.dart';
import '../../theme/tokens.dart';

class HowToPayScreen extends StatelessWidget {
  final NdColors colors;
  final String langCode; // en | ru | fa | ar
  final List<String> waysOn;

  const HowToPayScreen({
    super.key,
    required this.colors,
    required this.langCode,
    required this.waysOn,
  });

  bool get _isRtl => langCode == 'fa' || langCode == 'ar';

  @override
  Widget build(BuildContext context) {
    final c = colors;
    final sections = _buildSections();
    return Directionality(
      textDirection: _isRtl ? TextDirection.rtl : TextDirection.ltr,
      child: Scaffold(
        backgroundColor: c.bg,
        appBar: AppBar(
          backgroundColor: c.bg,
          foregroundColor: c.textPrimary,
          title: Text(_title()),
          elevation: 0,
        ),
        body: ListView.separated(
          padding: const EdgeInsets.all(18),
          itemCount: sections.length,
          separatorBuilder: (_, __) => const SizedBox(height: 12),
          itemBuilder: (_, i) {
            final sec = sections[i];
            return Container(
              padding: const EdgeInsets.all(14),
              decoration: BoxDecoration(
                color: c.surface,
                borderRadius: BorderRadius.circular(12),
                border: Border.all(color: c.border),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(sec.title, style: TextStyle(color: c.accent, fontSize: 13.5, fontWeight: FontWeight.w700)),
                  const SizedBox(height: 8),
                  ...sec.steps.map((s) => Padding(
                        padding: const EdgeInsets.only(bottom: 6),
                        child: Text(s, style: TextStyle(color: c.textPrimary, fontSize: 13, height: 1.45)),
                      )),
                ],
              ),
            );
          },
        ),
      ),
    );
  }

  String _title() {
    switch (langCode) {
      case 'ru':
        return 'Как оплатить';
      case 'fa':
        return 'راهنمای پرداخت';
      case 'ar':
        return 'طريقة الدفع';
      default:
        return 'How to pay';
    }
  }

  List<({String title, List<String> steps})> _buildSections() {
    final hasUsdt = waysOn.isEmpty || waysOn.contains('usdt');
    final hasSbp = waysOn.contains('sbp');
    final hasNgn = waysOn.contains('ngn');

    if (langCode == 'ru') {
      return [
        (
          title: 'Часть 1 — в приложении NEVERDARK',
          steps: const [
            '1. Откройте приложение. Ключ аккаунта создаётся автоматически. Откройте «Аккаунт» и сохраните его.',
            '2. Откройте «Тариф» и выберите 1 месяц, 3 месяца или 12 месяцев.',
            '3. Выберите способ оплаты: USDT или ₽ (СБП).',
            '4. Появится карточка оплаты с кодом (например, NV-4821), точной суммой, реквизитами и таймером 60 минут.',
            '5. Нажмите «Копировать точную сумму» и скопируйте UID или номер телефона.',
            '6. Выполните перевод и вернитесь в приложение.',
            '7. Нажмите «Я оплатил», укажите ваш UID Bybit или время перевода и нажмите «Отправить».',
            '8. Экран статуса обновится сам: Проверяем → Активно до [дата]. Обычно до 1 часа (08:00–23:00).',
            '9. Нажмите кнопку питания для подключения. Готово.',
          ],
        ),
        if (hasUsdt)
          (
            title: 'Часть 2A — USDT через Bybit (по UID)',
            steps: const [
              '1. Откройте Bybit → Активы → Перевод → Другому пользователю Bybit (по UID).',
              '2. Выберите монету USDT и вставьте UID из карточки оплаты.',
              '3. Вставьте точную сумму до последнего знака (например, 3.001).',
              '4. Подтвердите перевод. Комиссия 0%.',
            ],
          ),
        if (hasSbp)
          (
            title: 'Часть 2B — Рубли по СБП',
            steps: const [
              '1. Откройте банк → Платежи → Перевод по номеру телефона (СБП).',
              '2. Вставьте номер телефона, выберите банк получателя и проверьте имя.',
              '3. Введите точную сумму с копейками (например, 280.07) — копейки определяют ваш заказ.',
              '4. В комментарии укажите код заказа (например, NV-4821) и подтвердите.',
            ],
          ),
      ];
    }

    if (langCode == 'fa') {
      return [
        (
          title: 'بخش ۱ — در برنامه NEVERDARK',
          steps: const [
            '۱. برنامه را باز کنید. کلید حساب به صورت خودکار ساخته می‌شود. وارد بخش حساب شوید و آن را ذخیره کنید.',
            '۲. وارد بخش پلن شوید و ۱ ماهه، ۳ ماهه یا ۱۲ ماهه را انتخاب کنید.',
            '۳. روش پرداخت USDT (Bybit UID) را انتخاب کنید.',
            '۴. کارت پرداخت با کد سفارش (مثلاً NV-4821)، مبلغ دقیق و مهلت ۶۰ دقیقه نمایش داده می‌شود.',
            '۵. دکمه کپی مبلغ دقیق و کپی UID را بزنید.',
            '۶. پرداخت را انجام دهید و به برنامه برگردید.',
            '۷. روی «پرداخت کردم» بزنید، UID بایبیت خود یا زمان انتقال را وارد کرده و ارسال کنید.',
            '۸. صفحه وضعیت به طور خودکار به روز می‌شود تا پلن فعال شود. سپس دکمه روشن را بزنید.',
          ],
        ),
        if (hasUsdt)
          (
            title: 'بخش ۲ — پرداخت USDT (Bybit UID)',
            steps: const [
              '• انتقال داخلی Bybit: Bybit → Assets → Transfer → Bybit UID، ارز USDT، UID و مبلغ دقیق (مثلاً 3.001) را وارد کنید.',
              '• انتقال داخلی Bybit رایگان و فوری است.',
            ],
          ),
      ];
    }

    if (langCode == 'ar') {
      return [
        (
          title: 'القسم ١ — في تطبيق NEVERDARK',
          steps: const [
            '١. افتح التطبيق. يتم إنشاء مفتاح الحساب تلقائياً. افتح الحساب واحفظ المفتاح.',
            '٢. اختر الباقة (شهر واحد، ٣ أشهر أو ١٢ شهراً).',
            '٣. اختر الدفع عبر USDT (Bybit UID).',
            '٤. ستظهر بطاقة الدفع مع رمز الطلب (مثل NV-4821) والمبلغ الدقيق ومهلة ٦٠ دقيقة.',
            '٥. اضغط على نسخ المبلغ الدقيق ونسخ المعرف.',
            '٦. أتمم التحويل ثم عد إلى التطبيق.',
            '٧. اضغط «لقد دفعت»، أدخل معرف Bybit الخاص بك أو وقت التحويل ثم اضغط إرسال.',
            '٨. تتحقق الشاشة تلقائياً كل ٥ ثوانٍ حتى يتفعل الاشتراك، ثم اضغط زر التشغيل.',
          ],
        ),
        if (hasUsdt)
          (
            title: 'القسم ٢ — الدفع عبر USDT (Bybit UID)',
            steps: const [
              '• من حساب Bybit: افتح Assets → Transfer → Bybit UID، اختر USDT وأدخل الـ UID والمبلغ الدقيق (مثل 3.001).',
              '• التحويل الداخلي في Bybit مجاني وفوري.',
            ],
          ),
      ];
    }

    return [
      (
        title: 'Part 1 — In the NEVERDARK app',
        steps: const [
          '1. Open the app. Your Account Key is created automatically. Open Account and save it.',
          '2. Tap Plan and choose 1 month, 3 months, or 12 months.',
          '3. Choose USDT, ₽ (SBP), or ₦ (bank).',
          '4. The payment card shows your order code (e.g. NV-4821), exact amount, destination, and 60-minute timer.',
          '5. Tap Copy exact amount and Copy next to the UID, phone, or account number.',
          '6. Complete the transfer (Part 2), then return to the app.',
          '7. Tap I paid, enter your Bybit UID or the transfer time, and tap Send.',
          '8. The Status screen auto-checks every 5 seconds until Active until [date]. Usually under 1 hour (08:00–23:00).',
          '9. Tap Power ON. Done.',
        ],
      ),
      if (hasUsdt)
        (
          title: 'Part 2A — USDT from Bybit (UID internal transfer)',
          steps: const [
            '1. Open Bybit → Assets → Transfer → Send to another Bybit user by UID.',
            '2. Select USDT, paste the UID from the payment card, and enter the exact 3-decimal amount (e.g. 3.001).',
            '3. Confirm with your security code (0% fee, instant).',
          ],
        ),
      if (hasSbp)
        (
          title: 'Part 2B — Rubles by SBP (Russia)',
          steps: const [
            '1. Open your bank app → Payments → Transfer by phone number (SBP).',
            '2. Paste the phone number, select the recipient bank, and verify the recipient name.',
            '3. Enter the exact amount with kopecks (e.g. 280.07) — the kopecks identify your order.',
            '4. Type the order code (e.g. NV-4821) in Comment and confirm.',
          ],
        ),
      if (hasNgn)
        (
          title: 'Part 2C — Naira bank transfer (Nigeria)',
          steps: const [
            '1. Open your bank app → Transfer → To another bank.',
            '2. Enter the account number, select the bank, and verify the account name.',
            '3. Enter the exact amount (e.g. ₦4,757) and put the order code (e.g. NV-4821) in Narration.',
            '4. Confirm and enter the transfer time (plus session ID if shown) on the I paid screen.',
          ],
        ),
    ];
  }
}
