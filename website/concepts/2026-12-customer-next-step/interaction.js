const film = document.querySelector('video')
const playback = document.querySelector('.playback')
const clock = document.querySelector('.clock')
const chapters = document.querySelectorAll('.chapter')
const chapterSeconds = 5
const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)')

function updateTimeline() {
  const seconds = film.currentTime
  const current = Math.min(Math.floor(seconds / chapterSeconds), chapters.length - 1)
  clock.textContent = `00:${String(Math.floor(seconds)).padStart(2, '0')} / 00:15`
  chapters.forEach((chapter, index) => {
    const fraction = Math.min(1, Math.max(0, seconds / chapterSeconds - index))
    chapter.style.setProperty('--progress', `${fraction * 100}%`)
    if (index === current) chapter.setAttribute('aria-current', 'step')
    else chapter.removeAttribute('aria-current')
  })
}

function updatePlayback() {
  const [icon, label] = film.ended ? ['replay', '重播短片']
    : film.paused ? ['play', '播放短片'] : ['pause', '暂停短片']
  playback.setAttribute('aria-label', label)
  playback.querySelector('use').setAttribute('href', `#${icon}`)
}

function startPlayback() {
  film.play().catch(updatePlayback)
}

film.addEventListener('timeupdate', updateTimeline)
film.addEventListener('play', updatePlayback)
film.addEventListener('pause', updatePlayback)
film.addEventListener('ended', updatePlayback)
film.addEventListener('error', () => {
  film.remove()
  playback.hidden = true
  clock.textContent = '静态预览'
})
reducedMotion.addEventListener('change', () => {
  if (reducedMotion.matches) film.pause()
})
playback.addEventListener('click', () => {
  if (film.paused) startPlayback()
  else film.pause()
})
chapters.forEach((chapter, index) => {
  chapter.addEventListener('click', () => {
    film.currentTime = index * chapterSeconds
    updateTimeline()
    if (!reducedMotion.matches && !film.error) startPlayback()
  })
})
if (!reducedMotion.matches) startPlayback()

const inquiries = document.querySelectorAll('.messages button')
const switches = document.querySelectorAll('.agent [role=switch]')
const outcomes = document.querySelectorAll('.agent p')
const nextStep = document.querySelector('.handoff p')
const scenarios = [
  {
    results: Array.from(outcomes, paragraph => paragraph.textContent),
    answered: nextStep.textContent,
    humanReply: '回复小林，告诉他周六的营业时间是 10:00–18:00。',
    humanFollowUp: '小林只问营业时间，可以等他有新需求时再接着聊。',
  },
  {
    results: [
      '可以，周六 10:00–18:00 都能试骑。',
      '小周想周六到店试骑，预算约 3,000 元，具体时间待确认。',
      '结合前几次咨询，记下小周的用车需求和偏好。日常通勤，车身要轻。',
    ],
    answered: '问小周「周六上午还是下午方便？我帮你挑两辆轻便的车试试。」',
    humanReply: '回复小周周六可以试骑，再问他上午还是下午方便。',
    humanFollowUp: '店员可以看一下他的预算和试骑计划，再确认到店时间。',
  },
  {
    results: [
      '可以带车来店里检查一下。您什么时候方便过来？',
      '老顾客来咨询维修，暂未发现新的购车意向。',
      '结合过往对话，补充陈女士的折叠车换挡问题。',
    ],
    answered: '等陈女士回复到店时间，再和维修师傅确认。',
    humanReply: '回复陈女士，确认她什么时候方便带车到店检查。',
    humanFollowUp: '陈女士咨询维修，交给维修同事接着处理。',
  },
]
const disabledResults = ['由店员回复这条消息。', '由店员判断是否需要跟进。', '保留原有资料，暂停更新客户画像。']

function showOutcomes() {
  const scenario = scenarios[Array.from(inquiries).findIndex(item => item.ariaPressed === 'true')]
  const enabled = Array.from(switches, control => control.ariaChecked === 'true')
  outcomes.forEach((paragraph, index) => {
    paragraph.textContent = enabled[index] ? scenario.results[index] : disabledResults[index]
  })
  nextStep.textContent = !enabled[0] ? scenario.humanReply
    : !enabled[1] ? scenario.humanFollowUp
      : scenario.answered
}

inquiries.forEach(inquiry => {
  inquiry.addEventListener('click', () => {
    inquiries.forEach(item => { item.ariaPressed = String(item === inquiry) })
    showOutcomes()
  })
})
switches.forEach(control => {
  control.addEventListener('click', () => {
    control.ariaChecked = String(control.ariaChecked !== 'true')
    showOutcomes()
  })
})
