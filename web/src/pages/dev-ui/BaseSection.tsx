import { useState } from 'react'
import {
  Avatar,
  Button,
  CheckCircle,
  CountBadge,
  Divider,
  IconButton,
  Logo,
  Segmented,
  Skeleton,
  Spinner,
  Switch,
  TabPanel,
  Tabs,
  Tag,
  TextField,
  TextLink,
  type ButtonVariant,
  type IconButtonVariant,
  type PreviewState,
} from '@/shared/ui'
import { Demo, Item, Row, Section } from './Showcase'
import styles from './DevUi.module.css'

const BUTTON_VARIANTS: { variant: ButtonVariant; label: string; text: string }[] = [
  { variant: 'primary', label: 'Главная', text: 'Войти' },
  { variant: 'secondary', label: 'Вторичная', text: 'Отмена' },
  { variant: 'text', label: 'Текстовая', text: 'Повторить' },
  { variant: 'danger', label: 'Разрушительная', text: 'Удалить' },
  { variant: 'dangerText', label: 'Разрушительная текстовая', text: 'Покинуть группу' },
  { variant: 'success', label: 'Успех', text: 'Принять' },
]

const STATES: { label: string; preview?: PreviewState; disabled?: boolean; loading?: boolean }[] = [
  { label: 'Обычная' },
  { label: 'Наведение', preview: 'hover' },
  { label: 'Нажатие', preview: 'pressed' },
  { label: 'Фокус', preview: 'focus' },
  { label: 'Неактивна', disabled: true },
  { label: 'Загрузка', loading: true },
]

const ICON_BUTTON_VARIANTS: { variant: IconButtonVariant; label: string }[] = [
  { variant: 'ghost', label: 'Прозрачная' },
  { variant: 'secondary', label: 'Вторичная' },
  { variant: 'primary', label: 'Главная' },
]

const PEOPLE = [
  { id: 'u-anna', name: 'Анна Смирнова' },
  { id: 'u-oleg', name: 'Олег Ким' },
  { id: 'u-masha', name: 'Маша Петрова' },
  { id: 'u-igor', name: 'Игорь Соколов' },
  { id: 'u-dima', name: 'Дима Орлов' },
  { id: 'g-hike', name: 'Поход на выходных' },
  { id: 'g-games', name: 'Настолки по пятницам' },
  { id: 'guest-katya', name: 'Катя (гость)' },
]

export function BaseSection() {
  const [switchOn, setSwitchOn] = useState(true)
  const [segment, setSegment] = useState<'members' | 'chat'>('members')
  const [picked, setPicked] = useState(true)
  const [tab, setTab] = useState('members')
  const [login, setLogin] = useState('anna')

  return (
    <Section id="base" title="База">
      <Demo title="Логотип" note="Название — из web/.env (VITE_APP_NAME).">
        <Row>
          <Item label="M">
            <Logo />
          </Item>
          <Item label="L">
            <Logo size="l" />
          </Item>
        </Row>
      </Demo>

      <Demo title="Кнопка" note="Вид × состояние; размеры S / M / L; иконка слева; на всю ширину.">
        {BUTTON_VARIANTS.map(({ variant, label, text }) => (
          <Row key={variant} label={label}>
            {STATES.map((state) => (
              <Item key={state.label} label={state.label}>
                <Button
                  variant={variant}
                  data-preview={state.preview}
                  disabled={state.disabled}
                  loading={state.loading}
                >
                  {text}
                </Button>
              </Item>
            ))}
          </Row>
        ))}
        <Row label="Размеры и иконка">
          <Item label="S">
            <Button size="s" iconLeft="plus">
              Новый чат
            </Button>
          </Item>
          <Item label="M">
            <Button iconLeft="phone">Позвонить</Button>
          </Item>
          <Item label="L">
            <Button size="l" variant="secondary" iconLeft="link">
              Создать ссылку
            </Button>
          </Item>
          <Item label="L, загрузка">
            <Button size="l" loading>
              Создать аккаунт
            </Button>
          </Item>
        </Row>
        <Row label="На всю ширину">
          <Item label="fullWidth, L" wide>
            <Button size="l" fullWidth>
              Войти
            </Button>
          </Item>
        </Row>
      </Demo>

      <Demo title="Кнопка-иконка" note="Подпись обязательна — она же aria-label.">
        {ICON_BUTTON_VARIANTS.map(({ variant, label }) => (
          <Row key={variant} label={label}>
            {STATES.map((state) => (
              <Item key={state.label} label={state.label}>
                <IconButton
                  icon="more"
                  label="Ещё"
                  variant={variant}
                  data-preview={state.preview}
                  disabled={state.disabled}
                  loading={state.loading}
                />
              </Item>
            ))}
          </Row>
        ))}
        <Row label="Размеры">
          {([32, 40, 48] as const).map((size) => (
            <Item key={size} label={`${size}`}>
              <IconButton icon="mic" label="Микрофон" variant="secondary" size={size} />
            </Item>
          ))}
        </Row>
      </Demo>

      <Demo title="Ссылка">
        <Row>
          <Item label="Обычная">
            <TextLink to="/login">Войти</TextLink>
          </Item>
          <Item label="Наведение">
            <TextLink to="/login" data-preview="hover">
              Войти
            </TextLink>
          </Item>
          <Item label="Фокус">
            <TextLink href="#base" data-preview="focus">
              Уже есть аккаунт?
            </TextLink>
          </Item>
        </Row>
      </Demo>

      <Demo title="Поле ввода" note="На мобильном шрифт поля 16 px.">
        <Row>
          <Item label="Пустое, подпись и подсказка" wide>
            <TextField label="Логин" placeholder="Например, anna" hint="Латиница, цифры и _" />
          </Item>
          <Item label="Заполнено, очистить" wide>
            <TextField
              label="Логин"
              value={login}
              onChange={(event) => setLogin(event.target.value)}
              clearable
            />
          </Item>
          <Item label="Фокус" wide>
            <TextField label="Имя" defaultValue="Анна" data-preview="focus" />
          </Item>
          <Item label="Наведение" wide>
            <TextField label="Имя" defaultValue="Анна" data-preview="hover" />
          </Item>
          <Item label="Ошибка" wide>
            <TextField
              label="Пароль"
              type="password"
              defaultValue="1234"
              error="Пароль короче 8 символов"
              passwordToggle
            />
          </Item>
          <Item label="Неактивно" wide>
            <TextField label="Логин" defaultValue="anna" disabled hint="Логин изменить нельзя" />
          </Item>
          <Item label="Иконка слева, M" wide>
            <TextField
              aria-label="Поиск"
              placeholder="Поиск по имени или логину"
              iconLeft="search"
            />
          </Item>
          <Item label="Размер L, показать пароль" wide>
            <TextField
              label="Пароль"
              type="password"
              size="l"
              defaultValue="секретный"
              passwordToggle
            />
          </Item>
          <Item label="Кнопка справа" wide>
            <TextField
              aria-label="Ссылка"
              size="l"
              readOnly
              value="https://stream.example/g/3f9a1c"
              action={{ icon: 'copy', label: 'Копировать', onClick: () => undefined }}
            />
          </Item>
        </Row>
      </Demo>

      <Demo title="Переключатель, сегменты, чекбокс-кружок">
        <Row label="Переключатель">
          <Item label="Вкл">
            <Switch label="Звук" checked={switchOn} onChange={setSwitchOn} />
          </Item>
          <Item label="Выкл">
            <Switch label="Звук" checked={false} onChange={() => undefined} />
          </Item>
          <Item label="Наведение">
            <Switch label="Звук" checked={false} onChange={() => undefined} data-preview="hover" />
          </Item>
          <Item label="Фокус">
            <Switch label="Звук" checked onChange={() => undefined} data-preview="focus" />
          </Item>
          <Item label="Неактивен">
            <Switch label="Уведомления" checked={false} disabled onChange={() => undefined} />
          </Item>
        </Row>
        <Row label="Сегменты">
          <Item label="2 сегмента">
            <Segmented
              ariaLabel="Раздел"
              options={[
                { value: 'members', label: 'Участники' },
                { value: 'chat', label: 'Чат звонка' },
              ]}
              value={segment}
              onChange={setSegment}
            />
          </Item>
          <Item label="Наведение на невыбранный">
            <Segmented
              ariaLabel="Раздел"
              options={[
                { value: 'members', label: 'Участники' },
                { value: 'chat', label: 'Чат звонка' },
              ]}
              value="members"
              onChange={() => undefined}
              data-preview="hover"
            />
          </Item>
          <Item label="С иконками, на всю ширину" wide>
            <Segmented
              ariaLabel="Тема (пример)"
              fullWidth
              options={[
                { value: 'light', label: 'Светлая', icon: 'sun' },
                { value: 'dark', label: 'Тёмная', icon: 'moon' },
                { value: 'system', label: 'Как в системе', icon: 'monitor' },
              ]}
              value="system"
              onChange={() => undefined}
            />
          </Item>
        </Row>
        <Row label="Чекбокс-кружок">
          <Item label="Выбран">
            <CheckCircle label="Олег Ким" checked={picked} onChange={setPicked} />
          </Item>
          <Item label="Не выбран">
            <CheckCircle label="Маша Петрова" checked={false} onChange={() => undefined} />
          </Item>
          <Item label="Наведение">
            <CheckCircle
              label="Дима Орлов"
              checked={false}
              onChange={() => undefined}
              data-preview="hover"
            />
          </Item>
          <Item label="Фокус">
            <CheckCircle label="Игорь" checked onChange={() => undefined} data-preview="focus" />
          </Item>
          <Item label="Неактивен">
            <CheckCircle label="Анна" checked disabled onChange={() => undefined} />
          </Item>
        </Row>
      </Demo>

      <Demo
        title="Вкладки"
        note="Стрелки ←/→, Home/End. Панели — внутри Tabs: id связываются сами."
      >
        <Row>
          <Item label="С бейджем" wide>
            <Tabs
              tabs={[
                { id: 'members', label: 'Участники' },
                { id: 'chat', label: 'Чат звонка', badge: 3 },
              ]}
              value={tab}
              onChange={setTab}
              ariaLabel="Панель звонка"
            >
              <TabPanel id="members">
                <p className={styles.demoNote}>В звонке: Анна, Олег, Катя (гость)</p>
              </TabPanel>
              <TabPanel id="chat">
                <p className={styles.demoNote}>Чат не сохраняется и исчезнет после звонка</p>
              </TabPanel>
            </Tabs>
          </Item>
          <Item label="Без бейджа, наведение" wide>
            <Tabs
              tabs={[
                { id: 'members', label: 'Участники' },
                { id: 'chat', label: 'Чат звонка' },
              ]}
              value="members"
              onChange={() => undefined}
              data-preview="hover"
            />
          </Item>
        </Row>
      </Demo>

      <Demo title="Аватар" note="Цвет — хеш id (1–8), инициалы — первые буквы.">
        <Row label="Размеры">
          {([24, 32, 40, 48, 72, 96] as const).map((size) => (
            <Item key={size} label={`${size}`}>
              <Avatar name="Анна Смирнова" colorKey="u-anna" size={size} />
            </Item>
          ))}
        </Row>
        <Row label="Цвета: люди, группы, гость">
          {PEOPLE.map((person) => (
            <Item key={person.id} label={person.name}>
              <Avatar name={person.name} colorKey={person.id} size={48} />
            </Item>
          ))}
        </Row>
        <Row label="Говорит">
          <Item label="40">
            <Avatar name="Олег Ким" colorKey="u-oleg" speaking />
          </Item>
          <Item label="96">
            <Avatar name="Маша Петрова" colorKey="u-masha" size={96} speaking />
          </Item>
        </Row>
        <Row label="В сети (точка 25 %, не меньше 8 px)">
          {([24, 32, 40, 48, 72, 96] as const).map((size) => (
            <Item key={size} label={`${size}`}>
              <Avatar name="Игорь Лебедев" colorKey="u-igor" size={size} online />
            </Item>
          ))}
        </Row>
        <Row label="Был(а) в сети: плашка вместо точки (до 7 суток, от 40 px)">
          {(['сейчас', '5 мин', '59 мин', '3 ч', '2 д'] as const).map((label) => (
            <Item key={label} label={label}>
              <Avatar name="Игорь Лебедев" colorKey="u-igor" size={48} lastSeenLabel={label} />
            </Item>
          ))}
          <Item label="40, 5 мин">
            <Avatar name="Игорь Лебедев" colorKey="u-igor" lastSeenLabel="5 мин" />
          </Item>
          <Item label="40, 59 мин">
            <Avatar name="Игорь Лебедев" colorKey="u-igor" lastSeenLabel="59 мин" />
          </Item>
          <Item label="40, сейчас">
            <Avatar name="Игорь Лебедев" colorKey="u-igor" lastSeenLabel="сейчас" />
          </Item>
        </Row>
      </Demo>

      <Demo title="Бейдж, метка, спиннер">
        <Row label="Бейдж непрочитанных">
          <Item label="1">
            <CountBadge count={1} />
          </Item>
          <Item label="12">
            <CountBadge count={12} />
          </Item>
          <Item label="99">
            <CountBadge count={99} />
          </Item>
          <Item label="150 → 99+">
            <CountBadge count={150} />
          </Item>
        </Row>
        <Row label="Метка">
          <Item label="Нейтральная">
            <Tag>Гость</Tag>
          </Item>
          <Item label="Нейтральная">
            <Tag>Вы</Tag>
          </Item>
          <Item label="Акцентная">
            <Tag tone="accent">Создатель</Tag>
          </Item>
        </Row>
        <Row label="Спиннер">
          {([16, 20, 32] as const).map((size) => (
            <Item key={size} label={`${size}`}>
              <Spinner size={size} label="Загрузка" />
            </Item>
          ))}
        </Row>
      </Demo>

      <Demo title="Скелетон и разделитель">
        <Row>
          <Item label="Строка, кружок" wide>
            <div className={styles.stack}>
              <Skeleton width="60%" />
              <Skeleton width="90%" />
              <Skeleton variant="circle" size={40} />
            </div>
          </Item>
          <Item label="Элемент списка чатов" wide>
            <div className={styles.surface}>
              <Skeleton variant="chatItem" />
              <Skeleton variant="chatItem" />
            </div>
          </Item>
          <Item label="Пузырь" wide>
            <div className={styles.bubbleColumn}>
              <Skeleton variant="bubble" width="60%" />
              <Skeleton variant="bubble" width="40%" />
            </div>
          </Item>
        </Row>
        <Row>
          <Item label="Линия" wide>
            <Divider />
          </Item>
          <Item label="С подписью" wide>
            <Divider label="Непрочитанные сообщения" />
          </Item>
          <Item label="Дата" wide>
            <Divider label="Вчера" />
          </Item>
        </Row>
      </Demo>
    </Section>
  )
}
