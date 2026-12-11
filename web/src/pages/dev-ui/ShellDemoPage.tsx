import { useState } from 'react'
import { useNavigate } from 'react-router'
import { AppShell } from '@/app/layouts/AppShell'
import {
  Avatar,
  Button,
  CountBadge,
  EmptyState,
  IconButton,
  Logo,
  Segmented,
  Spinner,
  Switch,
  TabPanel,
  Tabs,
  Tag,
} from '@/shared/ui'
import { THEME_OPTIONS } from '@/shared/theme/options'
import { useTheme } from '@/shared/theme/useTheme'
import styles from './ShellDemo.module.css'

const CHATS = [
  {
    id: 'g-hike',
    name: 'Поход на выходных',
    preview: 'Олег: я за домик',
    time: '14:32',
    unread: 3,
  },
  {
    id: 'u-anna',
    name: 'Анна Смирнова',
    preview: 'Вы: Договорились, до вечера',
    time: '13:05',
    unread: 0,
  },
  { id: 'g-games', name: 'Настолки по пятницам', preview: 'Идёт звонок', time: '12:40', unread: 0 },
  { id: 'u-masha', name: 'Маша Петрова', preview: 'Пропущенный звонок', time: 'Вчера', unread: 1 },
  { id: 'u-igor', name: 'Игорь Соколов', preview: 'Спасибо!', time: 'Пн', unread: 0 },
]

const MEMBERS = [
  { id: 'u-anna', name: 'Анна Смирнова', tag: 'Создатель' },
  { id: 'u-oleg', name: 'Олег Ким' },
  { id: 'u-dima', name: 'Дима Орлов' },
  { id: 'guest-katya', name: 'Катя (гость)', tag: 'Гость' },
]

/**
 * Демонстрация каркаса /__ui/shell: все слоты AppShell заполнены заглушками,
 * переключатели включают баннер, правую панель, свёрнутый и развёрнутый звонок.
 */
export function ShellDemoPage() {
  const navigate = useNavigate()
  const { preference, setPreference } = useTheme()
  const [banner, setBanner] = useState(true)
  const [aside, setAside] = useState(true)
  const [callBar, setCallBar] = useState(true)
  const [callStage, setCallStage] = useState(false)
  const [mobileView, setMobileView] = useState<'list' | 'content'>('list')
  const [tab, setTab] = useState('members')

  const list = (
    <div className={styles.column}>
      <header className={styles.header}>
        <span className={styles.grow}>
          <Logo />
        </span>
        <IconButton icon="plus" label="Новый чат" />
        <IconButton icon="settings" label="Настройки" onClick={() => navigate('/__ui')} />
      </header>
      <ul className={styles.chatList}>
        {CHATS.map((chat, index) => (
          <li key={chat.id}>
            <button
              type="button"
              className={styles.chat}
              data-selected={index === 0 || undefined}
              onClick={() => setMobileView('content')}
            >
              <Avatar name={chat.name} colorKey={chat.id} size={48} />
              <span className={styles.chatText}>
                <span className={styles.chatTop}>
                  <span className={styles.chatName}>{chat.name}</span>
                  <span className={styles.chatTime}>{chat.time}</span>
                </span>
                <span className={styles.chatBottom}>
                  <span className={styles.chatPreview}>{chat.preview}</span>
                  <CountBadge count={chat.unread} />
                </span>
              </span>
            </button>
          </li>
        ))}
      </ul>
    </div>
  )

  const content = (
    <div className={styles.column}>
      <header className={styles.header}>
        <IconButton
          icon="arrowLeft"
          label="Назад к чатам"
          className={styles.mobileOnly}
          onClick={() => setMobileView('list')}
        />
        <Avatar name="Поход на выходных" colorKey="g-hike" />
        <span className={styles.titleBlock}>
          <span className={styles.title}>Поход на выходных</span>
          <span className={styles.subtitle}>4 участника</span>
        </span>
        <IconButton icon="phone" label="Начать звонок" onClick={() => setCallStage(true)} />
        <IconButton icon="users" label="Участники" onClick={() => setAside((value) => !value)} />
      </header>
      <div className={styles.scroll}>
        <div className={styles.controls}>
          <h1 className={styles.controlsTitle}>Демонстрация каркаса</h1>
          <p className={styles.note}>
            Меняйте ширину окна: &lt; 768 — один экран за раз, 768–1023 — панель поверх, ≥ 1024 —
            панель рядом, если переписке остаётся ≥ 480 px.
          </p>
          <Switch label="Баннер над списком" checked={banner} onChange={setBanner} />
          <Switch label="Правая панель" checked={aside} onChange={setAside} />
          <Switch label="Свёрнутый звонок" checked={callBar} onChange={setCallBar} />
          <Switch label="Развёрнутый звонок" checked={callStage} onChange={setCallStage} />
          <Segmented
            ariaLabel="Тема оформления"
            size="s"
            options={THEME_OPTIONS}
            value={preference}
            onChange={setPreference}
          />
          <Button variant="secondary" iconLeft="arrowLeft" onClick={() => navigate('/__ui')}>
            К витрине
          </Button>
        </div>
      </div>
    </div>
  )

  return (
    <AppShell
      list={list}
      mobileView={mobileView}
      banner={
        banner && (
          <div className={styles.banner} role="status">
            <Spinner size={16} />
            Нет соединения. Переподключаемся…
          </div>
        )
      }
      callBar={
        callBar && (
          <div className={styles.callBar}>
            <Avatar name="Олег Ким" colorKey="u-oleg" size={24} speaking />
            <span className={styles.callName}>Поход на выходных</span>
            <span className={styles.timer}>12:04</span>
            <IconButton icon="mic" label="Выключить микрофон" size={32} />
            <IconButton
              icon="maximize"
              label="Развернуть"
              size={32}
              onClick={() => setCallStage(true)}
            />
            <Button variant="danger" size="s" onClick={() => setCallBar(false)}>
              Выйти
            </Button>
          </div>
        )
      }
      callStage={
        callStage ? (
          <div className={styles.stage}>
            <header className={styles.header}>
              <span className={styles.titleBlock}>
                <span className={styles.title}>Поход на выходных</span>
                <span className={styles.subtitle}>12:04 · 3 из 5</span>
              </span>
              <IconButton icon="minimize" label="Свернуть" onClick={() => setCallStage(false)} />
            </header>
            <div className={styles.tiles}>
              {MEMBERS.slice(0, 3).map((member, index) => (
                <div key={member.id} className={styles.tile}>
                  <Avatar
                    name={member.name}
                    colorKey={member.id}
                    size={72}
                    speaking={index === 1}
                  />
                  <span>{member.name}</span>
                </div>
              ))}
            </div>
          </div>
        ) : undefined
      }
      aside={
        aside ? (
          <div className={styles.column}>
            <header className={styles.header}>
              <span className={styles.title}>Панель звонка</span>
              <IconButton icon="close" label="Закрыть панель" onClick={() => setAside(false)} />
            </header>
            <Tabs
              idPrefix="shell-aside"
              tabs={[
                { id: 'members', label: 'Участники' },
                { id: 'chat', label: 'Чат звонка', badge: 2 },
              ]}
              value={tab}
              onChange={setTab}
            />
            <TabPanel idPrefix="shell-aside" id="members" value={tab} className={styles.scroll}>
              <ul className={styles.members}>
                {MEMBERS.map((member) => (
                  <li key={member.id} className={styles.member}>
                    <Avatar name={member.name} colorKey={member.id} />
                    <span className={styles.chatName}>{member.name}</span>
                    {member.tag && (
                      <Tag tone={member.tag === 'Создатель' ? 'accent' : 'neutral'}>
                        {member.tag}
                      </Tag>
                    )}
                  </li>
                ))}
              </ul>
            </TabPanel>
            <TabPanel idPrefix="shell-aside" id="chat" value={tab} className={styles.scroll}>
              <EmptyState
                size="panel"
                icon="chat"
                title="Чат звонка"
                text="Здесь можно писать всем, кто в звонке, включая гостей"
              />
            </TabPanel>
          </div>
        ) : undefined
      }
      onAsideClose={() => setAside(false)}
    >
      {content}
    </AppShell>
  )
}
