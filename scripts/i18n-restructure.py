#!/usr/bin/env python3
"""Restructure the panel translation set.

* The admin console (activity log, group report, resellers) gets its own
  `pages.admin` namespace; the strings it used to borrow from `pages.clients`
  move there so no key is dead and none is shared by accident.
* Keys for surfaces that no longer exist (`menu.inboundGroups`,
  `pages.inbounds.myInboundGroups`, `createNew`) are dropped.
* Every locale ends up with exactly the en-US key set.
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

# Admin-console strings that move out of pages.clients.
MOVED_FROM_CLIENTS = [
    'somethingWentWrong',
    'createSuccess',
    'updateSuccess',
    'deleteSuccess',
    'groups',
    'clients',
    'inbounds',
    'depleted',
    'expired',
    'details',
    'actor',
    'target',
    'refresh',
    'total',
    'status',
    'activityLog',
    'groupTrafficReport',
    'clientCreate',
    'clientUpdate',
    'clientDelete',
    'clientAttach',
    'clientDetach',
    'resellers',
    'createReseller',
    'editReseller',
    'passwordKeep',
    'selectGroups',
]

# Dead keys: the surfaces they belonged to are gone.
DELETE_PATHS = [
    ('createNew',),
    ('menu', 'inboundGroups'),
    ('pages', 'inbounds', 'myInboundGroups'),
]

# New strings, per locale.
NEW_STRINGS = {
    'en-US': {
        'pages.admin.action': 'Action',
        'pages.admin.createdAt': 'Created at',
        'pages.admin.desc': 'Description',
        'pages.admin.name': 'Name',
        'pages.admin.operate': 'Menu',
        'pages.groups.groupDescription': 'Description',
        'pages.groups.optional': 'optional',
        'pages.inbounds.inboundGroups': 'Inbound groups',
        'pages.inbounds.tag': 'Tag',
        'pages.clients.inboundGroup': 'Inbound group',
        'pages.clients.selectGroup': 'Select a group to auto-assign its inbounds',
        'pages.groups.inboundMembers': 'Inbound members',
        'pages.groups.inboundCount': 'Inbound count',
        'pages.groups.addInboundsToGroup': 'Add inbounds to group',
    },
    'fa-IR': {
        'pages.admin.action': 'عملیات',
        'pages.admin.createdAt': 'تاریخ ایجاد',
        'pages.admin.desc': 'توضیحات',
        'pages.admin.name': 'نام',
        'pages.admin.operate': 'منو',
        'pages.groups.groupDescription': 'توضیحات',
        'pages.groups.optional': 'اختیاری',
        'pages.inbounds.inboundGroups': 'گروه‌های اینباند',
        'pages.inbounds.tag': 'تگ',
        'pages.clients.inboundGroup': 'گروه اینباند',
        'pages.clients.selectGroup': 'یک گروه انتخاب کنید تا اینباند‌های آن به طور خودکار انتخاب شوند',
        'pages.groups.inboundMembers': 'اعضای اینباند',
        'pages.groups.inboundCount': 'تعداد اینباند',
        'pages.groups.addInboundsToGroup': 'افزودن اینباند به گروه',
    },
    'ar-EG': {
        'pages.admin.action': 'الإجراء',
        'pages.admin.createdAt': 'تاريخ الإنشاء',
        'pages.admin.desc': 'الوصف',
        'pages.admin.name': 'الاسم',
        'pages.admin.operate': 'القائمة',
        'pages.groups.groupDescription': 'الوصف',
        'pages.groups.optional': 'اختياري',
        'pages.inbounds.inboundGroups': 'مجموعات الدخول',
        'pages.inbounds.tag': 'الوسم',
        'pages.clients.inboundGroup': 'مجموعة الدخول',
        'pages.clients.selectGroup': 'اختر مجموعة لتعيين مدخلاتها تلقائيًا',
        'pages.groups.inboundMembers': 'أعضاء المجموعة',
        'pages.groups.inboundCount': 'عدد المدخلات',
        'pages.groups.addInboundsToGroup': 'إضافة مدخلات إلى المجموعة',
    },
    'de-DE': {
        'pages.admin.action': 'Aktion',
        'pages.admin.createdAt': 'Erstellt am',
        'pages.admin.desc': 'Beschreibung',
        'pages.admin.name': 'Name',
        'pages.admin.operate': 'Menü',
        'pages.groups.groupDescription': 'Beschreibung',
        'pages.groups.optional': 'optional',
        'pages.inbounds.inboundGroups': 'Eingangsgruppen',
        'pages.inbounds.tag': 'Tag',
        'pages.clients.inboundGroup': 'Eingangsgruppe',
        'pages.clients.selectGroup': 'Wählen Sie eine Gruppe, um ihre Eingänge automatisch zuzuweisen',
        'pages.groups.inboundMembers': 'Eingänge der Gruppe',
        'pages.groups.inboundCount': 'Anzahl der Eingänge',
        'pages.groups.addInboundsToGroup': 'Eingänge zur Gruppe hinzufügen',
    },
    'es-ES': {
        'pages.admin.action': 'Acción',
        'pages.admin.createdAt': 'Creado el',
        'pages.admin.desc': 'Descripción',
        'pages.admin.name': 'Nombre',
        'pages.admin.operate': 'Menú',
        'pages.groups.groupDescription': 'Descripción',
        'pages.groups.optional': 'opcional',
        'pages.inbounds.inboundGroups': 'Grupos de entradas',
        'pages.inbounds.tag': 'Etiqueta',
        'pages.clients.inboundGroup': 'Grupo de entradas',
        'pages.clients.selectGroup': 'Seleccione un grupo para asignar sus entradas automáticamente',
        'pages.groups.inboundMembers': 'Entradas del grupo',
        'pages.groups.inboundCount': 'Número de entradas',
        'pages.groups.addInboundsToGroup': 'Añadir entradas al grupo',
    },
    'id-ID': {
        'pages.admin.action': 'Tindakan',
        'pages.admin.createdAt': 'Dibuat pada',
        'pages.admin.desc': 'Deskripsi',
        'pages.admin.name': 'Nama',
        'pages.admin.operate': 'Menu',
        'pages.groups.groupDescription': 'Deskripsi',
        'pages.groups.optional': 'opsional',
        'pages.inbounds.inboundGroups': 'Grup inbound',
        'pages.inbounds.tag': 'Tag',
        'pages.clients.inboundGroup': 'Grup inbound',
        'pages.clients.selectGroup': 'Pilih grup untuk otomatis memilih inbound-nya',
        'pages.groups.inboundMembers': 'Anggota inbound',
        'pages.groups.inboundCount': 'Jumlah inbound',
        'pages.groups.addInboundsToGroup': 'Tambahkan inbound ke grup',
    },
    'ja-JP': {
        'pages.admin.action': '操作',
        'pages.admin.createdAt': '作成日時',
        'pages.admin.desc': '説明',
        'pages.admin.name': '名前',
        'pages.admin.operate': 'メニュー',
        'pages.groups.groupDescription': '説明',
        'pages.groups.optional': '任意',
        'pages.inbounds.inboundGroups': 'インバウンドグループ',
        'pages.inbounds.tag': 'タグ',
        'pages.clients.inboundGroup': 'インバウンドグループ',
        'pages.clients.selectGroup': 'グループを選択すると、そのインバウンドが自動的に選択されます',
        'pages.groups.inboundMembers': 'グループ内のインバウンド',
        'pages.groups.inboundCount': 'インバウンド数',
        'pages.groups.addInboundsToGroup': 'グループにインバウンドを追加',
    },
    'pt-BR': {
        'pages.admin.action': 'Ação',
        'pages.admin.createdAt': 'Criado em',
        'pages.admin.desc': 'Descrição',
        'pages.admin.name': 'Nome',
        'pages.admin.operate': 'Menu',
        'pages.groups.groupDescription': 'Descrição',
        'pages.groups.optional': 'opcional',
        'pages.inbounds.inboundGroups': 'Grupos de entradas',
        'pages.inbounds.tag': 'Tag',
        'pages.clients.inboundGroup': 'Grupo de entradas',
        'pages.clients.selectGroup': 'Selecione um grupo para atribuir suas entradas automaticamente',
        'pages.groups.inboundMembers': 'Entradas do grupo',
        'pages.groups.inboundCount': 'Número de entradas',
        'pages.groups.addInboundsToGroup': 'Adicionar entradas ao grupo',
    },
    'ru-RU': {
        'pages.admin.action': 'Действие',
        'pages.admin.createdAt': 'Создано',
        'pages.admin.desc': 'Описание',
        'pages.admin.name': 'Название',
        'pages.admin.operate': 'Меню',
        'pages.groups.groupDescription': 'Описание',
        'pages.groups.optional': 'необязательно',
        'pages.inbounds.inboundGroups': 'Группы входящих',
        'pages.inbounds.tag': 'Тег',
        'pages.clients.inboundGroup': 'Группа входящих',
        'pages.clients.selectGroup': 'Выберите группу, чтобы автоматически назначить её входящие',
        'pages.groups.inboundMembers': 'Входящие группы',
        'pages.groups.inboundCount': 'Количество входящих',
        'pages.groups.addInboundsToGroup': 'Добавить входящие в группу',
    },
    'sk-SK': {
        'pages.admin.action': 'Akcia',
        'pages.admin.createdAt': 'Vytvorené',
        'pages.admin.desc': 'Popis',
        'pages.admin.name': 'Názov',
        'pages.admin.operate': 'Ponuka',
        'pages.groups.groupDescription': 'Popis',
        'pages.groups.optional': 'voliteľné',
        'pages.inbounds.inboundGroups': 'Skupiny inboundov',
        'pages.inbounds.tag': 'Značka',
        'pages.clients.inboundGroup': 'Skupina inboundov',
        'pages.clients.selectGroup': 'Vyberte skupinu a jej inboundy sa automaticky označia',
        'pages.groups.inboundMembers': 'Inboundy skupiny',
        'pages.groups.inboundCount': 'Počet inboundov',
        'pages.groups.addInboundsToGroup': 'Pridať inboundy do skupiny',
    },
    'tr-TR': {
        'pages.admin.action': 'İşlem',
        'pages.admin.createdAt': 'Oluşturulma',
        'pages.admin.desc': 'Açıklama',
        'pages.admin.name': 'Ad',
        'pages.admin.operate': 'Menü',
        'pages.groups.groupDescription': 'Açıklama',
        'pages.groups.optional': 'isteğe bağlı',
        'pages.inbounds.inboundGroups': 'Gelen grup',
        'pages.inbounds.tag': 'Etiket',
        'pages.clients.inboundGroup': 'Gelen grubu',
        'pages.clients.selectGroup': 'Gelenleri otomatik seçmek için bir grup seçin',
        'pages.groups.inboundMembers': 'Grup üyeleri',
        'pages.groups.inboundCount': 'Gelen sayısı',
        'pages.groups.addInboundsToGroup': 'Gruba gelen ekle',
    },
    'uk-UA': {
        'pages.admin.action': 'Дія',
        'pages.admin.createdAt': 'Створено',
        'pages.admin.desc': 'Опис',
        'pages.admin.name': 'Назва',
        'pages.admin.operate': 'Меню',
        'pages.groups.groupDescription': 'Опис',
        'pages.groups.optional': 'необовʼязково',
        'pages.inbounds.inboundGroups': 'Групи вхідних',
        'pages.inbounds.tag': 'Тег',
        'pages.clients.inboundGroup': 'Група вхідних',
        'pages.clients.selectGroup': 'Виберіть групу, щоб її вхідні призначилися автоматично',
        'pages.groups.inboundMembers': 'Вхідні групи',
        'pages.groups.inboundCount': 'Кількість вхідних',
        'pages.groups.addInboundsToGroup': 'Додати вхідні до групи',
    },
    'vi-VN': {
        'pages.admin.action': 'Hành động',
        'pages.admin.createdAt': 'Thời điểm tạo',
        'pages.admin.desc': 'Mô tả',
        'pages.admin.name': 'Tên',
        'pages.admin.operate': 'Menu',
        'pages.groups.groupDescription': 'Mô tả',
        'pages.groups.optional': 'tùy chọn',
        'pages.inbounds.inboundGroups': 'Nhóm inbound',
        'pages.inbounds.tag': 'Thẻ',
        'pages.clients.inboundGroup': 'Nhóm inbound',
        'pages.clients.selectGroup': 'Chọn một nhóm để tự động gán các inbound của nhóm đó',
        'pages.groups.inboundMembers': 'Thành viên inbound của nhóm',
        'pages.groups.inboundCount': 'Số inbound',
        'pages.groups.addInboundsToGroup': 'Thêm inbound vào nhóm',
    },
    'zh-CN': {
        'pages.admin.action': '操作',
        'pages.admin.createdAt': '创建时间',
        'pages.admin.desc': '描述',
        'pages.admin.name': '名称',
        'pages.admin.operate': '菜单',
        'pages.groups.groupDescription': '描述',
        'pages.groups.optional': '可选',
        'pages.inbounds.inboundGroups': '入站组',
        'pages.inbounds.tag': '标签',
        'pages.clients.inboundGroup': '入站组',
        'pages.clients.selectGroup': '选择一个组以自动选中其所有入站',
        'pages.groups.inboundMembers': '组内入站',
        'pages.groups.inboundCount': '入站数量',
        'pages.groups.addInboundsToGroup': '向组添加入站',
    },
    'zh-TW': {
        'pages.admin.action': '操作',
        'pages.admin.createdAt': '建立時間',
        'pages.admin.desc': '描述',
        'pages.admin.name': '名稱',
        'pages.admin.operate': '選單',
        'pages.groups.groupDescription': '描述',
        'pages.groups.optional': '選填',
        'pages.inbounds.inboundGroups': '入站組',
        'pages.inbounds.tag': '標籤',
        'pages.clients.inboundGroup': '入站組',
        'pages.clients.selectGroup': '選擇一個組以自動選取其所有入站',
        'pages.groups.inboundMembers': '組內入站',
        'pages.groups.inboundCount': '入站數量',
        'pages.groups.addInboundsToGroup': '向組加入入站',
    },
}

# The admin console reuses these pages.clients strings; they move with it.
REUSED_FROM_CLIENTS = ['disable', 'upload', 'download']


def get_path(obj, path):
    for part in path:
        if not isinstance(obj, dict) or part not in obj:
            return None
        obj = obj[part]
    return obj


def set_path(obj, path, value):
    for part in path[:-1]:
        obj = obj.setdefault(part, {})
    obj[path[-1]] = value


def delete_path(obj, path):
    for part in path[:-1]:
        if not isinstance(obj, dict) or part not in obj:
            return
        obj = obj[part]
    if isinstance(obj, dict):
        obj.pop(path[-1], None)


def transform(locale, data):
    pages = data.setdefault('pages', {})
    clients = pages.setdefault('clients', {})
    admin = pages.setdefault('admin', {})

    # 1. Move the admin-console strings out of pages.clients.
    for key in MOVED_FROM_CLIENTS:
        if key in clients:
            admin[key] = clients.pop(key)
    for key in REUSED_FROM_CLIENTS:
        if key in clients:
            admin.setdefault(key, clients[key])

    # 2. Add the locale's new strings.
    for dotted, value in NEW_STRINGS[locale].items():
        set_path(data, dotted.split('.'), value)

    # 3. Drop the keys whose surfaces are gone.
    for path in DELETE_PATHS:
        delete_path(data, list(path))

    return data


def main():
    files = sorted(f for f in os.listdir(TRANSLATION_DIR) if f.endswith('.json'))
    for filename in files:
        locale = filename[:-5]
        path = os.path.join(TRANSLATION_DIR, filename)
        with open(path, encoding='utf-8') as handle:
            data = json.load(handle)
        data = transform(locale, data)
        with open(path, 'w', encoding='utf-8') as handle:
            json.dump(data, handle, ensure_ascii=False, indent=2)
            handle.write('\n')
        print(f'updated {filename}')


if __name__ == '__main__':
    sys.exit(main())
