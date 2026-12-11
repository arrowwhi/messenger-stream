import { ICONS, Icon, type IconName } from '@/shared/ui'
import { Demo, Item, Row, Section } from './Showcase'
import styles from './DevUi.module.css'

const COLOR_GROUPS: { title: string; tokens: string[] }[] = [
  {
    title: 'Фон',
    tokens: ['bg-app', 'bg-surface', 'bg-raised', 'bg-subtle', 'bg-selected', 'bg-overlay'],
  },
  {
    title: 'Границы',
    tokens: ['border-default', 'border-strong', 'border-focus', 'border-raised'],
  },
  {
    title: 'Текст',
    tokens: ['text-primary', 'text-secondary', 'text-tertiary', 'text-on-accent', 'text-disabled'],
  },
  { title: 'Акцент', tokens: ['accent-solid', 'accent-solid-hover', 'accent-text'] },
  {
    title: 'Пузыри',
    tokens: ['bubble-own', 'bubble-own-meta', 'bubble-own-accent', 'bubble-other'],
  },
  { title: 'Состояния', tokens: ['state-hover', 'state-pressed'] },
  { title: 'Успех', tokens: ['success-solid', 'success-text', 'success-bg', 'success-on-bg'] },
  { title: 'Опасность', tokens: ['danger-solid', 'danger-text', 'danger-bg', 'danger-on-bg'] },
  { title: 'Предупреждение', tokens: ['warning-bg', 'warning-on-bg', 'shadow-color'] },
  {
    title: 'Аватары',
    tokens: [1, 2, 3, 4, 5, 6, 7, 8].map((n) => `avatar-${n}`),
  },
]

const TEXT_STYLES: { name: string; token: string; sample: string; tnum?: boolean }[] = [
  { name: 'Заголовок/L · 600 24/32', token: '--text-title-l', sample: 'Вход' },
  { name: 'Заголовок/M · 600 20/28', token: '--text-title-m', sample: 'Пригласить гостя' },
  { name: 'Заголовок/S · 600 17/24', token: '--text-title-s', sample: 'Поход на выходных' },
  {
    name: 'Текст/Обычный · 400 15/22',
    token: '--text-body',
    sample: 'Берём палатку или снимаем домик?',
  },
  { name: 'Текст/Акцент · 500 15/22', token: '--text-body-accent', sample: 'Анна Смирнова' },
  {
    name: 'Текст/Обычный-16 · 400 16/24',
    token: '--text-body-16',
    sample: 'Поле ввода на мобильном',
  },
  { name: 'Мелкий/Обычный · 400 13/18', token: '--text-small', sample: 'Олег: я за домик' },
  { name: 'Мелкий/Акцент · 500 13/18', token: '--text-small-accent', sample: 'Маша Петрова' },
  { name: 'Подпись/Обычная · 400 12/16', token: '--text-caption', sample: '14:32 · Вчера' },
  {
    name: 'Подпись/Акцент · 600 12/16',
    token: '--text-caption-accent',
    sample: 'Создатель · Гость',
  },
  { name: 'Таймер · 600 32/40, tnum', token: '--text-timer', sample: '12:04', tnum: true },
]

const SPACES = ['0-5', '1', '2', '3', '4', '5', '6', '8', '10', '12']
const RADII = ['sm', 'md', 'chip', 'lg', 'bubble', 'full']
const SHADOWS = [
  { name: 'Тень/S', token: '--shadow-s' },
  { name: 'Тень/M', token: '--shadow-m' },
  { name: 'Тень/L', token: '--shadow-l' },
]

function Swatches({ theme }: { theme: 'light' | 'dark' }) {
  return (
    <div className={styles.themePanel} data-theme={theme}>
      <h4>{theme === 'light' ? 'Светлая' : 'Тёмная'}</h4>
      {COLOR_GROUPS.map((group) => (
        <div key={group.title} className={styles.swatchGroup}>
          <span className={styles.rowLabel}>{group.title}</span>
          <div className={styles.swatches}>
            {group.tokens.map((token) => (
              <div key={token} className={styles.swatch}>
                <span className={styles.swatchColor} style={{ background: `var(--${token})` }} />
                <span>--{token}</span>
              </div>
            ))}
          </div>
        </div>
      ))}
    </div>
  )
}

export function FoundationSection() {
  return (
    <Section id="foundation" title="Основа">
      <Demo title="Цвета" note="Обе темы рядом: подложка задаёт data-theme. Акцент — в accent.css.">
        <div className={styles.themes}>
          <Swatches theme="light" />
          <Swatches theme="dark" />
        </div>
      </Demo>

      <Demo title="Типографика" note="Inter Variable, латиница и кириллица из пакета, без CDN.">
        {TEXT_STYLES.map((style) => (
          <div key={style.token} className={styles.typeRow}>
            <span className={styles.typeName}>{style.name}</span>
            <span
              className={styles.typeSample}
              style={{
                font: `var(${style.token})`,
                fontVariantNumeric: style.tnum ? 'tabular-nums' : undefined,
              }}
            >
              {style.sample}
            </span>
          </div>
        ))}
      </Demo>

      <Demo title="Отступы">
        <Row>
          {SPACES.map((space) => (
            <Item key={space} label={`--space-${space}`}>
              <span className={styles.spaceBar} style={{ width: `var(--space-${space})` }} />
            </Item>
          ))}
        </Row>
      </Demo>

      <Demo title="Радиусы">
        <Row>
          {RADII.map((radius) => (
            <Item key={radius} label={`--radius-${radius}`}>
              <span
                className={styles.radiusBox}
                style={{ borderRadius: `var(--radius-${radius})` }}
              />
            </Item>
          ))}
        </Row>
      </Demo>

      <Demo title="Тени" note="В тёмной теме у приподнятых элементов — граница border/default.">
        <Row>
          {SHADOWS.map((shadow) => (
            <Item key={shadow.token} label={shadow.name}>
              <span className={styles.shadowBox} style={{ boxShadow: `var(${shadow.token})` }} />
            </Item>
          ))}
        </Row>
      </Demo>

      <Demo title="Иконки" note="Lucide, толщина 2, размеры 16 / 20 / 24, цвет — currentColor.">
        <Row label="Размеры">
          {([16, 20, 24] as const).map((size) => (
            <Item key={size} label={`${size}`}>
              <Icon name="phone" size={size} />
            </Item>
          ))}
        </Row>
        <div className={styles.icons}>
          {(Object.keys(ICONS) as IconName[]).map((name) => (
            <div key={name} className={styles.iconCell}>
              <Icon name={name} size={24} />
              <span>{name}</span>
            </div>
          ))}
        </div>
      </Demo>
    </Section>
  )
}
