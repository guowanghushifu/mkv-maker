import type { ResolveWarning } from './api/types';

export type Locale = 'zh' | 'en';

export const localeStorageKey = 'mkv-maker-locale';

type MessageSet = {
  layout: {
    appTitle: string;
    shellNavAria: string;
    contextAria: string;
    contextLabels: {
      source: string;
      playlist: string;
      output: string;
    };
    localeToggle: string;
    themeLight: string;
    themeDark: string;
    themeToLight: string;
    themeToDark: string;
    backToScan: string;
    viewActiveJob: string;
    buildTimeTitle: string;
    buildTimeFallback: string;
    readyState: string;
    lockedState: string;
    pendingValue: string;
    steps: Record<'login' | 'scan' | 'bdinfo' | 'editor' | 'review', string>;
  };
  status: {
    running: string;
    succeeded: string;
    failed: string;
  };
  login: {
    title: string;
    passwordLabel: string;
    passwordPlaceholder: string;
    continueButton: string;
    passwordRequired: string;
    showPassword: string;
    hidePassword: string;
  };
  scan: {
    title: string;
    scanButton: string;
    scanningButton: string;
    nextButton: string;
    empty: string;
    searchPlaceholder: string;
    clearSearch: string;
    sortByModified: string;
    sortByName: string;
    noSearchMatches: string;
    typeBDMV: string;
    typeISO: string;
    selectSource: (name: string) => string;
  };
  bdinfo: {
    title: string;
    placeholder: string;
    clearButton: string;
    sampleTitle: string;
    backButton: string;
    submitButton: string;
    submittingButton: string;
    resolvingHint: string;
  };
  editor: {
    title: string;
    titleLabel: string;
    titlePlaceholder: string;
    videoTrackNameLabel: string;
    videoSourceAttributes: string;
    releaseGroupLabel: string;
    releaseGroupPlaceholder: string;
    liveFilenamePreview: string;
    outputFilename: string;
    resetFilenameButton: string;
    filenameErrors: {
      empty: string;
      missing_extension: string;
      invalid_chars: string;
    };
    warningsHeading: string;
    audioHeading: string;
    subtitlesHeading: string;
    recommendButton: string;
    recommendAudio: string;
    recommendSubtitles: string;
    selectAll: string;
    deselectAll: string;
    noSubtitles: string;
    backButton: string;
    nextButton: string;
    columns: {
      drag: string;
      id: string;
      track: string;
      language: string;
      audioFormat: string;
      include: string;
      default: string;
      forced: string;
    };
    dragTrack: (name: string) => string;
    moveUp: (name: string) => string;
    moveDown: (name: string) => string;
    trackName: (name: string) => string;
    language: (name: string) => string;
    include: (name: string) => string;
    default: (name: string) => string;
    forced: (name: string) => string;
  };
  review: {
    title: string;
    finalTrackList: string;
    video: string;
    audio: string;
    subtitle: string;
    defaultFlag: string;
    forcedFlag: string;
    backButton: string;
    startRemuxButton: string;
    startingRemuxButton: string;
    stopRemuxButton: string;
    stoppingRemuxButton: string;
    startNextRemuxButton: string;
    overwriteConflictTitle: string;
    overwriteConflictHint: (path: string) => string;
    confirmOverwriteButton: string;
    cancelOverwriteButton: string;
    monitorOnlyHint: string;
    currentRemux: string;
    path: string;
    progress: string;
    commandPreview: string;
    logOutput: string;
    waitingForLogOutput: string;
    remuxCompletedNotificationTitle: string;
    remuxCompletedNotificationBody: (outputName: string) => string;
  };
  app: {
    loginFailed: string;
    loginRateLimited: string;
    scanFailed: string;
    bdinfoParseFailed: string;
    currentJobRunning: string;
    resolveInProgress: string;
    submitFailed: string;
    stopFailed: string;
  };
};

export const messages: Record<Locale, MessageSet> = {
  zh: {
    layout: {
      appTitle: 'MKV Remux',
      shellNavAria: '工作流步骤',
      contextAria: '当前会话',
      contextLabels: {
        source: '片源',
        playlist: '播放列表',
        output: '输出',
      },
      localeToggle: '中文 / EN',
      themeLight: '浅色',
      themeDark: '深色',
      themeToLight: '切换到浅色主题',
      themeToDark: '切换到深色主题',
      backToScan: '返回扫描',
      viewActiveJob: '查看进行中任务',
      buildTimeTitle: '构建时间',
      buildTimeFallback: '未注入',
      readyState: '就绪',
      lockedState: '未登录',
      pendingValue: '等待上一步',
      steps: {
        login: '登录',
        scan: '扫描',
        bdinfo: 'BDInfo',
        editor: '轨道',
        review: '执行',
      },
    },
    status: {
      running: '进行中',
      succeeded: '已完成',
      failed: '失败',
    },
    login: {
      title: '登录',
      passwordLabel: '密码',
      passwordPlaceholder: '请输入密码',
      continueButton: '继续',
      passwordRequired: '请输入密码。',
      showPassword: '显示密码',
      hidePassword: '隐藏密码',
    },
    scan: {
      title: '扫描片源',
      scanButton: '扫描片源',
      scanningButton: '扫描中...',
      nextButton: '下一步',
      empty: '暂无片源，支持 BDMV 目录和 ISO 文件。',
      searchPlaceholder: '按名称或路径筛选...',
      clearSearch: '清除筛选',
      sortByModified: '最新修改',
      sortByName: '名称 A-Z',
      noSearchMatches: '没有匹配的片源。',
      typeBDMV: 'BDMV',
      typeISO: 'ISO',
      selectSource: (name: string) => `选择 ${name}`,
    },
    bdinfo: {
      title: 'BDInfo',
      placeholder: '粘贴完整 BDInfo 文本...',
      clearButton: '清空',
      sampleTitle: 'BDInfo 样例',
      backButton: '返回',
      submitButton: '下一步',
      submittingButton: '解析中...',
      resolvingHint: '正在检测播放列表与轨道信息，大型光盘可能需要 10–60 秒...',
    },
    editor: {
      title: '轨道编辑',
      titleLabel: '标题',
      titlePlaceholder: 'Nightcrawler.2014',
      videoTrackNameLabel: '视频轨道名称',
      videoSourceAttributes: '视频属性',
      releaseGroupLabel: '发行组',
      releaseGroupPlaceholder: 'ROBOT',
      liveFilenamePreview: '实时预览',
      outputFilename: '输出文件名',
      resetFilenameButton: '重置',
      filenameErrors: {
        empty: '输出文件名不能为空。',
        missing_extension: '输出文件名必须以 .mkv 结尾且包含文件名。',
        invalid_chars: '输出文件名不能包含 / \\ : * ? " < > | 或以句点结尾。',
      },
      warningsHeading: '解析警告',
      audioHeading: '音频',
      subtitlesHeading: '字幕',
      recommendButton: '猜你喜欢',
      recommendAudio: '猜你喜欢音频',
      recommendSubtitles: '猜你喜欢字幕',
      selectAll: '全选',
      deselectAll: '全不选',
      noSubtitles: '未发现字幕轨道。',
      backButton: '返回',
      nextButton: '下一步',
      columns: {
        drag: '排序',
        id: 'ID',
        track: '轨道',
        language: '语言',
        audioFormat: '音轨格式',
        include: '保留',
        default: '默认',
        forced: '强制',
      },
      dragTrack: (name: string) => `拖拽 ${name}`,
      moveUp: (name: string) => `上移 ${name}`,
      moveDown: (name: string) => `下移 ${name}`,
      trackName: (name: string) => `轨道名称 ${name}`,
      language: (name: string) => `语言 ${name}`,
      include: (name: string) => `保留 ${name}`,
      default: (name: string) => `默认 ${name}`,
      forced: (name: string) => `强制 ${name}`,
    },
    review: {
      title: '确认与执行',
      finalTrackList: '输出轨道',
      video: '视频',
      audio: '音频',
      subtitle: '字幕',
      defaultFlag: '默认',
      forcedFlag: '强制',
      backButton: '返回',
      startRemuxButton: '开始 Remux',
      startingRemuxButton: '启动中...',
      stopRemuxButton: '紧急停止',
      stoppingRemuxButton: '停止中...',
      startNextRemuxButton: '开始新的 Remux',
      overwriteConflictTitle: '输出文件已存在',
      overwriteConflictHint: (path: string) => `目标文件已存在：${path}。确认后将覆盖该文件。`,
      confirmOverwriteButton: '覆盖并开始',
      cancelOverwriteButton: '取消',
      monitorOnlyHint: '正在监控后台运行的 Remux 任务。',
      currentRemux: '当前任务',
      path: '输出路径',
      progress: '进度',
      commandPreview: '命令',
      logOutput: '日志',
      waitingForLogOutput: '等待日志输出...',
      remuxCompletedNotificationTitle: 'Remux 已完成',
      remuxCompletedNotificationBody: (outputName: string) => `输出已就绪：${outputName}`,
    },
    app: {
      loginFailed: '登录失败。',
      loginRateLimited: '登录失败次数过多，请稍后再试。',
      scanFailed: '片源扫描失败。',
      bdinfoParseFailed: 'BDInfo 解析失败。',
      currentJobRunning: '已有转封装任务在运行，请等待其完成。',
      resolveInProgress: '当前已有轨道解析正在进行，请稍候。',
      submitFailed: '启动转封装任务失败。',
      stopFailed: '停止转封装任务失败。',
    },
  },
  en: {
    layout: {
      appTitle: 'MKV Remux',
      shellNavAria: 'Workflow steps',
      contextAria: 'Current session',
      contextLabels: {
        source: 'Source',
        playlist: 'Playlist',
        output: 'Output',
      },
      localeToggle: '中文 / EN',
      themeLight: 'Light',
      themeDark: 'Dark',
      themeToLight: 'Switch to light theme',
      themeToDark: 'Switch to dark theme',
      backToScan: 'Back to Scan',
      viewActiveJob: 'View Active Job',
      buildTimeTitle: 'Build Time',
      buildTimeFallback: 'Not injected',
      readyState: 'Ready',
      lockedState: 'Locked',
      pendingValue: 'Waiting',
      steps: {
        login: 'Login',
        scan: 'Scan',
        bdinfo: 'BDInfo',
        editor: 'Tracks',
        review: 'Review',
      },
    },
    status: {
      running: 'Running',
      succeeded: 'Succeeded',
      failed: 'Failed',
    },
    login: {
      title: 'Login',
      passwordLabel: 'Password',
      passwordPlaceholder: 'Enter password',
      continueButton: 'Continue',
      passwordRequired: 'Password is required.',
      showPassword: 'Show password',
      hidePassword: 'Hide password',
    },
    scan: {
      title: 'Scan Sources',
      scanButton: 'Scan Sources',
      scanningButton: 'Scanning...',
      nextButton: 'Continue',
      empty: 'No sources yet. Supports BDMV folders and ISO files.',
      searchPlaceholder: 'Filter by name or path...',
      clearSearch: 'Clear filter',
      sortByModified: 'Latest Modified',
      sortByName: 'Name A-Z',
      noSearchMatches: 'No matching sources.',
      typeBDMV: 'BDMV',
      typeISO: 'ISO',
      selectSource: (name: string) => `Select ${name}`,
    },
    bdinfo: {
      title: 'BDInfo',
      placeholder: 'Paste full BDInfo text...',
      clearButton: 'Clear',
      sampleTitle: 'BDInfo Example',
      backButton: 'Back',
      submitButton: 'Continue',
      submittingButton: 'Parsing...',
      resolvingHint: 'Inspecting playlist and tracks via MakeMKV; large sources may take 10–60 seconds...',
    },
    editor: {
      title: 'Track Editor',
      titleLabel: 'Title',
      titlePlaceholder: 'Nightcrawler.2014',
      videoTrackNameLabel: 'Video track name',
      videoSourceAttributes: 'Video',
      releaseGroupLabel: 'Release group',
      releaseGroupPlaceholder: 'ROBOT',
      liveFilenamePreview: 'Preview',
      outputFilename: 'Output filename',
      resetFilenameButton: 'Reset',
      filenameErrors: {
        empty: 'Output filename is required.',
        missing_extension: 'Output filename must end with .mkv and include a file name.',
        invalid_chars: 'Output filename cannot contain / \\ : * ? " < > | or end with a period.',
      },
      warningsHeading: 'Warnings',
      audioHeading: 'Audio',
      subtitlesHeading: 'Subtitles',
      recommendButton: 'Recommended',
      recommendAudio: 'Recommend audio tracks',
      recommendSubtitles: 'Recommend subtitle tracks',
      selectAll: 'Select All',
      deselectAll: 'Deselect All',
      noSubtitles: 'No subtitle tracks found.',
      backButton: 'Back',
      nextButton: 'Continue',
      columns: {
        drag: 'Move',
        id: 'ID',
        track: 'Track',
        language: 'Language',
        audioFormat: 'Format',
        include: 'Include',
        default: 'Default',
        forced: 'Forced',
      },
      dragTrack: (name: string) => `Drag ${name}`,
      moveUp: (name: string) => `Move up ${name}`,
      moveDown: (name: string) => `Move down ${name}`,
      trackName: (name: string) => `Track name ${name}`,
      language: (name: string) => `Language ${name}`,
      include: (name: string) => `Include ${name}`,
      default: (name: string) => `Default ${name}`,
      forced: (name: string) => `Forced ${name}`,
    },
    review: {
      title: 'Review & Remux',
      finalTrackList: 'Output Tracks',
      video: 'Video',
      audio: 'Audio',
      subtitle: 'Subtitle',
      defaultFlag: 'default',
      forcedFlag: 'forced',
      backButton: 'Back',
      startRemuxButton: 'Start Remux',
      startingRemuxButton: 'Starting...',
      stopRemuxButton: 'Emergency Stop',
      stoppingRemuxButton: 'Stopping...',
      startNextRemuxButton: 'Start Next Remux',
      overwriteConflictTitle: 'Output File Exists',
      overwriteConflictHint: (path: string) => `Target already exists: ${path}. Confirm to overwrite.`,
      confirmOverwriteButton: 'Overwrite & Start',
      cancelOverwriteButton: 'Cancel',
      monitorOnlyHint: 'Monitoring active background remux task.',
      currentRemux: 'Current Task',
      path: 'Path',
      progress: 'Progress',
      commandPreview: 'Command',
      logOutput: 'Log',
      waitingForLogOutput: 'Waiting for log output...',
      remuxCompletedNotificationTitle: 'Remux completed',
      remuxCompletedNotificationBody: (outputName: string) => `Output ready: ${outputName}`,
    },
    app: {
      loginFailed: 'Login failed.',
      loginRateLimited: 'Too many failed login attempts. Please try again later.',
      scanFailed: 'Source scan failed.',
      bdinfoParseFailed: 'BDInfo parse failed.',
      currentJobRunning: 'A remux is already running. Please wait for it to finish.',
      resolveInProgress: 'Another track resolution is already in progress. Please wait.',
      submitFailed: 'Failed to start remux job.',
      stopFailed: 'Failed to stop remux job.',
    },
  },
};

export function getMessages(locale: Locale): MessageSet {
  return messages[locale];
}

export function formatResolveWarning(warning: ResolveWarning, locale: Locale): string {
  const params = warning.params ?? {};

  switch (warning.code) {
    case 'multi_angle_playlist':
      if (params.playlist && params.count && params.titleId) {
        return locale === 'zh'
          ? `播放列表 ${params.playlist} 在 MakeMKV 中匹配到 ${params.count} 个多视角标题；已选用标题 ${params.titleId}。`
          : `Playlist ${params.playlist} matched ${params.count} angle titles in MakeMKV; using title ${params.titleId}.`;
      }
      return warning.message;
    case 'video_codec_mismatch':
      if (params.bdinfo && params.makemkv) {
        return locale === 'zh'
          ? `视频编码与 BDInfo 不一致：BDInfo 为 ${params.bdinfo}，MakeMKV 为 ${params.makemkv}。`
          : `Video codec differs between BDInfo (${params.bdinfo}) and MakeMKV (${params.makemkv}).`;
      }
      return warning.message;
    case 'video_resolution_mismatch':
      if (params.bdinfo && params.makemkv) {
        return locale === 'zh'
          ? `视频分辨率与 BDInfo 不一致：BDInfo 为 ${params.bdinfo}，MakeMKV 为 ${params.makemkv}。`
          : `Video resolution differs between BDInfo (${params.bdinfo}) and MakeMKV (${params.makemkv}).`;
      }
      return warning.message;
    case 'video_dv_mismatch': {
      const fromMakeMKV =
        params.source === 'makemkv' ||
        (!params.source && warning.message.toLowerCase().includes('enabled dolby vision'));
      if (fromMakeMKV) {
        return locale === 'zh'
          ? 'MakeMKV 检测到杜比视界视频流，但 BDInfo 文本未标注杜比视界；已自动开启杜比视界合并。'
          : 'MakeMKV detected a Dolby Vision stream even though BDInfo did not report Dolby Vision; enabled Dolby Vision merge.';
      }
      return locale === 'zh'
        ? 'BDInfo 标注了杜比视界，但 MakeMKV 未在该播放列表中检测到杜比视界视频流。'
        : 'BDInfo reported Dolby Vision, but MakeMKV did not detect a Dolby Vision stream in this playlist.';
    }
    case 'audio_alignment_mismatch':
      if (params.makemkv && params.bdinfo && params.matched) {
        return locale === 'zh'
          ? `音轨数量或语言与 BDInfo 不一致（MakeMKV ${params.makemkv} 条，BDInfo ${params.bdinfo} 条）；已按语言匹配 ${params.matched} 条。`
          : `Audio track count/language mismatch between MakeMKV (${params.makemkv}) and BDInfo (${params.bdinfo}); matched ${params.matched} tracks.`;
      }
      return warning.message;
    case 'subtitle_alignment_mismatch':
      if (params.makemkv && params.bdinfo && params.matched) {
        return locale === 'zh'
          ? `字幕数量或语言与 BDInfo 不一致（MakeMKV ${params.makemkv} 条，BDInfo ${params.bdinfo} 条）；已按语言匹配 ${params.matched} 条。`
          : `Subtitle track count/language mismatch between MakeMKV (${params.makemkv}) and BDInfo (${params.bdinfo}); matched ${params.matched} tracks.`;
      }
      return warning.message;
    default:
      return warning.message;
  }
}

export function loadStoredLocale(): Locale {
  if (typeof window === 'undefined') {
    return 'zh';
  }
  const stored = window.localStorage.getItem(localeStorageKey);
  return stored === 'en' ? 'en' : 'zh';
}

export function saveStoredLocale(locale: Locale): void {
  if (typeof window === 'undefined') {
    return;
  }
  window.localStorage.setItem(localeStorageKey, locale);
}
