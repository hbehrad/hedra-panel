#!/usr/bin/env python3
"""Add the reseller client-group keys to every locale.

The in-flight reseller client-group work added two keys to en-US and fa-IR
only. The i18n contract test requires every locale to carry exactly the
en-US key set, so the remaining locales get the same two keys.
"""

import json
import os
import sys

TRANSLATION_DIR = os.path.join(
    os.path.dirname(os.path.dirname(os.path.abspath(__file__))),
    'internal',
    'web',
    'translation',
)

KEYS = {
    'en-US': (
        'Client groups (tags) — reseller sees only these',
        'Client-name groups this reseller may assign to clients and see in its client list',
    ),
    'fa-IR': (
        'گروه‌های کلاینت (برچسب) — رسلر فقط این‌ها را می‌بیند',
        'گروه‌های نام کلاینت که این رسلر می‌تواند به کلاینت‌ها نسبت دهد و در لیست کلاینت خود ببیند',
    ),
    'ar-EG': (
        'مجموعات العملاء (الوسوم) — يرى الوكيل هذه فقط',
        'مجموعات أسماء العملاء التي يمكن لهذا الوكيل إسنادها للعملاء ورؤيتها في قائمة العملاء',
    ),
    'de-DE': (
        'Kundengruppen (Tags) — der Reseller sieht nur diese',
        'Kunden-Namensgruppen, die dieser Reseller den Kunden zuweisen und in seiner Kundenliste sehen darf',
    ),
    'es-ES': (
        'Grupos de clientes (etiquetas) — el revendedor solo ve estos',
        'Grupos por nombre de cliente que este revendedor puede asignar a los clientes y ver en su lista de clientes',
    ),
    'id-ID': (
        'Grup klien (tag) — reseller hanya melihat ini',
        'Grup berbasis nama klien yang boleh给定 reseller ini ke klien dan dilihat di daftar kliennya',
    ),
    'ja-JP': (
        'クライアントグループ（タグ）— リセララーにはこれらのグループのみ表示されます',
        'このリセララーがクライアントに割り当て、クライアント一覧で確認できるクライアント名グループ',
    ),
    'pt-BR': (
        'Grupos de clientes (tags) — o revendedor vê apenas estes',
        'Grupos por nome de cliente que este revendedor pode atribuir aos clientes e ver na sua lista de clientes',
    ),
    'ru-RU': (
        'Группы клиентов (теги) — реселлер видит только эти',
        'Группы по имени клиента, которые этот реселлер может назначать клиентам и видеть в своём списке клиентов',
    ),
    'sk-SK': (
        'Skupiny klientov (značky) — predajca vidí iba tieto',
        'Skupiny podľa názvu klienta, ktoré tento predajca môže priraďovať klientom a vidieť v svojom zozname klientov',
    ),
    'tr-TR': (
        'Müşteri grupları (etiketler) — satıcı yalnızca bunları görür',
        'Bu satıcının müşterilere atayabileceği ve müşteri listesinde görebileceği müşteri adı grupları',
    ),
    'uk-UA': (
        'Групи клієнтів (теги) — реселер бачить лише ці',
        'Групи за назвою клієнта, які цей реселер може призначати клієнтам і бачити у своєму списку клієнтів',
    ),
    'vi-VN': (
        'Nhóm khách hàng (thẻ) — nhà phân phối chỉ thấy những nhóm này',
        'Các nhóm theo tên khách hàng mà nhà phân phối này có thể gán cho khách hàng và xem trong danh sách khách hàng của họ',
    ),
    'zh-CN': (
        '客户分组（标签）— 经销商只能看到这些',
        '该经销商可以分配给客户并在自己的客户列表中看到的客户名称分组',
    ),
    'zh-TW': (
        '客戶分組（標籤）— 經銷商只能看到這些',
        '該經銷商可以指派給客戶並在自己的客戶清單中看到的客戶名稱分組',
    ),
}


def main():
    files = sorted(f for f in os.listdir(TRANSLATION_DIR) if f.endswith('.json'))
    for filename in files:
        locale = filename[:-5]
        if locale not in KEYS:
            print(f'no translation for {locale}, skipped', file=sys.stderr)
            continue
        path = os.path.join(TRANSLATION_DIR, filename)
        with open(path, encoding='utf-8') as handle:
            data = json.load(handle)
        admin = data.setdefault('pages', {}).setdefault('admin', {})
        select, hint = KEYS[locale]
        admin['selectClientGroups'] = select
        admin['clientGroupsHint'] = hint
        with open(path, 'w', encoding='utf-8') as handle:
            json.dump(data, handle, ensure_ascii=False, indent=2)
            handle.write('\n')
        print(f'updated {filename}')


if __name__ == '__main__':
    sys.exit(main())
