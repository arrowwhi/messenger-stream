import { useRef, useState } from 'react'
import {
  AuthCard,
  Avatar,
  Button,
  ConfirmDialog,
  CopyField,
  EmptyState,
  IconButton,
  Menu,
  MenuPreview,
  Modal,
  PageError,
  Popover,
  Segmented,
  SettingsRow,
  Switch,
  TextField,
  TextLink,
  toast,
  type MenuItem,
  type PopoverPlacement,
} from '@/shared/ui'
import { Demo, Item, Row, Section } from './Showcase'
import styles from './DevUi.module.css'

type ModalDemo = '480-sheet' | '400-sheet' | '480-page' | null

const MEMBER_MENU: MenuItem[] = [
  { id: 'owner', label: 'Сделать создателем', icon: 'crown', onSelect: () => undefined },
  { id: 'copy', label: 'Скопировать логин', icon: 'copy', onSelect: () => undefined },
  { id: 'later', label: 'Позвонить', icon: 'phone', disabled: true, onSelect: () => undefined },
  {
    id: 'remove',
    label: 'Удалить из группы',
    icon: 'trash',
    danger: true,
    onSelect: () => undefined,
  },
]

const USERS = [
  { id: 'u-anna', name: 'Анна Смирнова' },
  { id: 'u-oleg', name: 'Олег Ким' },
  { id: 'u-masha', name: 'Маша Петрова' },
  { id: 'u-igor', name: 'Игорь Соколов' },
  { id: 'u-dima', name: 'Дима Орлов' },
]

const VOTERS = [
  { id: 'u-anna', name: 'Анна Смирнова' },
  { id: 'u-oleg', name: 'Олег Ким' },
  { id: 'u-dima', name: 'Дима Орлов' },
]

const INVITE_URL = 'https://stream.example/register/7c1e94b2d0'

export function FeedbackSection() {
  const [modal, setModal] = useState<ModalDemo>(null)
  const [confirm, setConfirm] = useState<'remove' | 'transfer' | null>(null)
  const [confirmLoading, setConfirmLoading] = useState(false)
  const [popoverOpen, setPopoverOpen] = useState(false)
  const [placement, setPlacement] = useState<PopoverPlacement>('bottom-start')
  const [notifications, setNotifications] = useState(true)
  const popoverAnchor = useRef<HTMLButtonElement>(null)

  const menuItems = MEMBER_MENU.map((item) => ({
    ...item,
    onSelect: () => toast.show({ text: `Выбрано: ${item.label}` }),
  }))

  const runConfirm = () => {
    setConfirmLoading(true)
    window.setTimeout(() => {
      setConfirmLoading(false)
      setConfirm(null)
      toast.show({ tone: 'success', text: 'Готово' })
    }, 1500)
  }

  return (
    <Section id="shell" title="Каркас и обратная связь">
      <Demo
        title="Каркас приложения"
        note="Список, переписка, правая панель, свёрнутый звонок, баннер."
      >
        <Row>
          <TextLink to="/__ui/shell">Открыть демонстрацию каркаса →</TextLink>
        </Row>
      </Demo>

      <Demo
        title="Модальное окно"
        note="Нативный <dialog>: фокус внутри, Esc и клик по затемнению закрывают. На мобильном — нижний лист или страница."
      >
        <Row>
          <Button variant="secondary" onClick={() => setModal('480-sheet')}>
            480 · нижний лист
          </Button>
          <Button variant="secondary" onClick={() => setModal('400-sheet')}>
            400 · нижний лист
          </Button>
          <Button variant="secondary" onClick={() => setModal('480-page')}>
            480 · страница
          </Button>
        </Row>
        <Row label="Подтверждение">
          <Button variant="secondary" onClick={() => setConfirm('remove')}>
            Разрушительное
          </Button>
          <Button variant="secondary" onClick={() => setConfirm('transfer')}>
            Обычное
          </Button>
        </Row>
      </Demo>

      <Demo
        title="Меню и поповер"
        note="Меню: стрелки, Home/End, Esc; на мобильном — нижний лист. Поповер переворачивается, если не хватает места."
      >
        <Row>
          <Item label="Меню (нажмите)">
            <Menu
              label="Действия с участником"
              align="start"
              items={menuItems}
              trigger={(props) => (
                <IconButton
                  {...props}
                  icon="more"
                  label="Действия с участником"
                  variant="secondary"
                />
              )}
            />
          </Item>
          <Item label="Пункты: обычный, наведение, неактивный, разрушительный">
            <MenuPreview items={MEMBER_MENU} hoverId="copy" />
          </Item>
        </Row>
        <Row label="Поповер">
          <Segmented
            ariaLabel="Положение поповера"
            size="s"
            options={[
              { value: 'bottom-start', label: 'Снизу' },
              { value: 'top-end', label: 'Сверху' },
            ]}
            value={placement === 'bottom-start' ? 'bottom-start' : 'top-end'}
            onChange={(value) => setPlacement(value)}
          />
          <Button
            ref={popoverAnchor}
            variant="secondary"
            aria-expanded={popoverOpen}
            onClick={() => setPopoverOpen((open) => !open)}
          >
            Кто поставил реакцию
          </Button>
          <Popover
            anchorRef={popoverAnchor}
            open={popoverOpen}
            onClose={() => setPopoverOpen(false)}
            placement={placement}
            aria-label="Поставили реакцию"
            role="dialog"
          >
            <div className={styles.popoverList}>
              {VOTERS.map((person) => (
                <div key={person.id} className={styles.person}>
                  <Avatar name={person.name} colorKey={person.id} size={32} />
                  <span className={styles.personName}>{person.name}</span>
                </div>
              ))}
            </div>
          </Popover>
        </Row>
      </Demo>

      <Demo
        title="Тосты"
        note="Десктоп — снизу слева, мобильный — сверху. Пауза при наведении и фокусе."
      >
        <Row>
          <Button variant="secondary" onClick={() => toast.show({ text: 'Ссылка скопирована' })}>
            Нейтральный
          </Button>
          <Button
            variant="secondary"
            onClick={() => toast.show({ tone: 'success', text: 'Сохранено' })}
          >
            Успех
          </Button>
          <Button
            variant="secondary"
            onClick={() =>
              toast.show({
                tone: 'error',
                text: 'Не удалось отправить',
                action: { label: 'Повторить', onClick: () => undefined },
              })
            }
          >
            Ошибка с действием
          </Button>
          <Button
            variant="secondary"
            onClick={() =>
              toast.show({
                text: 'Игорь покинул звонок',
                action: { label: 'Позвонить', onClick: () => undefined },
              })
            }
          >
            Нейтральный с действием
          </Button>
        </Row>
      </Demo>

      <Demo title="Пустое состояние и ошибка страницы">
        <Row>
          <Item label="Страница" wide>
            <div className={styles.surface}>
              <EmptyState
                icon="chat"
                title="Пока нет чатов"
                text="Напишите кому-нибудь из друзей или соберите группу"
                action={
                  <>
                    <Button iconLeft="plus">Новый чат</Button>
                    <Button variant="secondary" iconLeft="users">
                      Создать группу
                    </Button>
                  </>
                }
              />
            </div>
          </Item>
          <Item label="Панель" wide>
            <div className={styles.surface}>
              <EmptyState
                size="panel"
                icon="search"
                title="Никого не нашли"
                text="Проверьте имя или логин"
              />
            </div>
          </Item>
        </Row>
        <Item label="Ошибка страницы" wide>
          <div className={styles.surface}>
            <PageError
              title="Приглашение недействительно"
              text="Ссылка уже использована или отозвана. Попросите новую у того, кто вас пригласил"
              action={<Button>Войти</Button>}
            />
          </div>
        </Item>
      </Demo>

      <Demo title="Карточка входа" note="На мобильном — без рамки, во всю ширину.">
        <div className={`${styles.surface} ${styles.surfaceTall}`}>
          <div className={styles.authHolder}>
            <AuthCard
              title="Вход"
              footer="Регистрация — только по приглашению. Попросите ссылку у друзей"
            >
              <TextField label="Логин" size="l" autoComplete="off" />
              <TextField
                label="Пароль"
                size="l"
                type="password"
                passwordToggle
                autoComplete="off"
              />
              <Button size="l" fullWidth>
                Войти
              </Button>
            </AuthCard>
          </div>
        </div>
      </Demo>

      <Demo title="Поле со ссылкой и строка настроек">
        <CopyField
          label="Ссылка-приглашение"
          value={INVITE_URL}
          onCopied={() => toast.show({ text: 'Ссылка скопирована' })}
        />
        <div className={styles.surface}>
          <SettingsRow
            title="Уведомления в браузере"
            description="Работают, пока вкладка открыта"
            control={
              <Switch
                label="Уведомления в браузере"
                hideLabel
                checked={notifications}
                onChange={setNotifications}
              />
            }
          />
          <SettingsRow
            title="Тема"
            control={
              <Segmented
                ariaLabel="Тема (пример)"
                options={[
                  { value: 'light', label: 'Светлая' },
                  { value: 'dark', label: 'Тёмная' },
                  { value: 'system', label: 'Как в системе' },
                ]}
                value="system"
                onChange={() => undefined}
              />
            }
          />
          <SettingsRow
            title="Приглашения"
            description="Вы пригласили 2 человек"
            onClick={() => undefined}
          />
          <SettingsRow
            title="Выйти"
            description="Наведение (data-preview)"
            onClick={() => undefined}
            data-preview="hover"
          />
          <SettingsRow
            title="Аккаунт"
            control={
              <Button variant="dangerText" size="s">
                Выйти
              </Button>
            }
          />
        </div>
      </Demo>

      <Modal
        open={modal === '480-sheet'}
        onClose={() => setModal(null)}
        title="Пригласить гостя"
        width={480}
        mobile="sheet"
        footer={
          <>
            <Button variant="dangerText" onClick={() => setModal(null)}>
              Отозвать ссылку
            </Button>
            <Button onClick={() => setModal(null)}>Готово</Button>
          </>
        }
      >
        <div className={styles.modalText}>
          <p>
            Гость сможет говорить, слушать и видеть экран. Чат группы он не увидит. Ссылка
            перестанет работать, когда звонок закончится.
          </p>
          <CopyField
            value="https://stream.example/g/3f9a1c5e"
            onCopied={() => toast.show({ text: 'Ссылка скопирована' })}
          />
        </div>
      </Modal>

      <Modal
        open={modal === '400-sheet'}
        onClose={() => setModal(null)}
        title="Комната заполнена"
        width={400}
        mobile="sheet"
        footer={<Button onClick={() => setModal(null)}>Понятно</Button>}
      >
        <p className={styles.modalText}>В звонке уже 5 человек — это максимум. Попробуйте позже.</p>
      </Modal>

      <Modal
        open={modal === '480-page'}
        onClose={() => setModal(null)}
        title="Новый чат"
        width={480}
        mobile="page"
      >
        <div className={styles.modalText}>
          <TextField
            aria-label="Поиск"
            placeholder="Поиск по имени или логину"
            iconLeft="search"
            clearable
          />
          {USERS.map((person) => (
            <div key={person.id} className={styles.person}>
              <Avatar name={person.name} colorKey={person.id} />
              <span className={styles.personName}>{person.name}</span>
            </div>
          ))}
        </div>
      </Modal>

      <ConfirmDialog
        open={confirm === 'remove'}
        title="Удалить Олега из группы?"
        text="Он перестанет видеть переписку. Вернуть можно, добавив снова."
        confirmLabel="Удалить"
        danger
        loading={confirmLoading}
        onConfirm={runConfirm}
        onCancel={() => setConfirm(null)}
      />
      <ConfirmDialog
        open={confirm === 'transfer'}
        title="Передать группу Маше?"
        text="Вы останетесь участником."
        confirmLabel="Передать"
        loading={confirmLoading}
        onConfirm={runConfirm}
        onCancel={() => setConfirm(null)}
      />
    </Section>
  )
}
