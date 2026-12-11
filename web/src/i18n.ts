import type { ResolveWarning } from './api/types';

export type Locale = 'zh' | 'en';

export const localeStorageKey = 'mkv-maker-locale';

type MessageSet = {
  layout: {
    appTitle: string;
    appSubtitle: string;
    contextTitle: string;
    contextLabels: {
      source: string;
      playlist: string;
      output: string;
      task: string;
    };
    localeToggle: string;
    backToScan: string;
    viewActiveJob: string;
    shellNavAria: string;
    buildTimeTitle: string;
    buildTimeFallback: string;
    stepNumbers: Record<'scan' | 'bdinfo' | 'editor' | 'review', string>;
    stepDescriptions: Record<'scan' | 'bdinfo' | 'editor' | 'review', string>;
    summaryLabels: {
      source: string;
      playlist: string;
      output: string;
      status: string;
    };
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
  };
  scan: {
    title: string;
    subtitle: string;
    scanButton: string;
    scanningButton: string;
    nextButton: string;
    empty: string;
    searchPlaceholder: string;
    sortByModified: string;
    sortByName: string;
    noSearchMatches: string;
    columns: {
      select: string;
      name: string;
      type: string;
      path: string;
      size: string;
      modified: string;
    };
    typeBDMV: string;
    typeISO: string;
    selectSource: (name: string) => string;
  };
  bdinfo: {
    title: string;
    description: string;
    placeholder: string;
    sampleTitle: string;
    backButton: string;
    submitButton: string;
    submittingButton: string;
    resolvingHint: string;
  };
  editor: {
    title: string;
    titleLabel: string;
    titleHint: string;
    videoTrackNameLabel: string;
    videoSourceAttributes: string;
    releaseGroupLabel: string;
    releaseGroupPlaceholder: string;
    releaseGroupHint: string;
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
    description: string;
    source: string;
    playlist: string;
    filename: string;
    outputPath: string;
    dolbyVisionMergeEnabled: string;
    yes: string;
    no: string;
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
    scanFailed: string;
    bdinfoParseFailed: string;
    currentJobRunning: string;
    submitFailed: string;
    stopFailed: string;
  };
};

export const messages: Record<Locale, MessageSet> = {
  zh: {
    layout: {
      appTitle: 'MKV Remux Tool',
      appSubtitle: '蓝光 Remux 工作流控制台',
      contextTitle: '当前会话',
      contextLabels: {
        source: '片源',
        playlist: '播放列表',
        output: '输出',
        task: '任务',
      },
      localeToggle: '中文 / EN',
      backToScan: '返回扫描',
      viewActiveJob: '查看进行中任务',
      shellNavAria: '工作流分区',
      buildTimeTitle: '构建时间',
      buildTimeFallback: '未注入',
      stepNumbers: {
        scan: '01',
        bdinfo: '02',
        editor: '03',
        review: '04',
      },
      stepDescriptions: {
        scan: '检测输入片源并选择要处理的光盘。',
        bdinfo: '粘贴并校验必填的 BDInfo 文本。',
        editor: '检查标题、语言、默认轨与输出命名。',
        review: '确认最终轨道集合并监控 Remux 执行。',
      },
      summaryLabels: {
        source: '已选片源',
        playlist: '播放列表',
        output: '输出',
        status: '任务状态',
      },
      readyState: '就绪',
      lockedState: '未登录',
      pendingValue: '等待上一步',
      steps: {
        login: '登录',
        scan: '扫描',
        bdinfo: 'BDInfo提取',
        editor: '轨道编辑',
        review: '任务概览',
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
    },
    scan: {
      title: '扫描片源',
      subtitle: '支持已解压的 BDMV 目录和 ISO 文件作为工作流输入。',
      scanButton: '扫描片源',
      scanningButton: '扫描中...',
      nextButton: '下一步',
      empty: '暂无片源，请先扫描 BDMV 目录或 ISO 文件。',
      searchPlaceholder: '按名称或路径筛选片源...',
      sortByModified: '排序：最新修改',
      sortByName: '排序：名称 A-Z',
      noSearchMatches: '没有匹配的片源。',
      columns: {
        select: '选择',
        name: '名称',
        type: '类型',
        path: '路径',
        size: '大小',
        modified: '修改时间',
      },
      typeBDMV: 'BDMV 目录',
      typeISO: 'ISO 文件',
      selectSource: (name: string) => `选择 ${name}`,
    },
    bdinfo: {
      title: 'BDInfo信息',
      description: '请粘贴 BDInfo 文本。此步骤必填，无法跳过。',
      placeholder: '请在这里粘贴完整 BDInfo 文本',
      sampleTitle: 'BDInfo 样例',
      backButton: '返回',
      submitButton: '下一步',
      submittingButton: '解析中...',
      resolvingHint: '正在通过 MakeMKV 检测播放列表、杜比视界与轨道信息，大型 BDMV/ISO 可能需要 10–60 秒...',
    },
    editor: {
      title: '轨道编辑器',
      titleLabel: '标题',
      titleHint: '建议名称+年份，示例：Nightcrawler.2014',
      videoTrackNameLabel: '视频轨道名称',
      videoSourceAttributes: '视频源属性',
      releaseGroupLabel: '发行组',
      releaseGroupPlaceholder: '例如：CHD',
      releaseGroupHint: '选填，填写后自动追加在文件名末尾，示例：-CHD',
      liveFilenamePreview: '实时文件名预览',
      outputFilename: '输出文件名',
      resetFilenameButton: '重置为预览',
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
      noSubtitles: '此草稿中未发现字幕。',
      backButton: '返回',
      nextButton: '下一步',
      columns: {
        drag: '移动',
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
      title: '预览',
      description: '确认数据并开始REMUX。',
      source: '片源',
      playlist: '播放列表',
      filename: '文件名',
      outputPath: '输出路径',
      dolbyVisionMergeEnabled: '杜比视界合并已启用',
      yes: '是',
      no: '否',
      finalTrackList: '最终轨道列表与顺序',
      video: '视频',
      audio: '音频',
      subtitle: '字幕',
      defaultFlag: '默认',
      forcedFlag: '强制',
      backButton: '返回',
      startRemuxButton: '开始REMUX',
      startingRemuxButton: '正在REMUX...',
      stopRemuxButton: '紧急停止 REMUX',
      stoppingRemuxButton: '正在停止 REMUX...',
      startNextRemuxButton: '开始新的REMUX',
      overwriteConflictTitle: '输出文件已存在',
      overwriteConflictHint: (path: string) => `目标文件已存在：${path}。确认后将覆盖该文件并开始 Remux。`,
      confirmOverwriteButton: '覆盖并开始 Remux',
      cancelOverwriteButton: '取消',
      monitorOnlyHint: '当前正在监控后台运行的 Remux 任务（无本地编辑草稿）。',
      currentRemux: '当前任务',
      path: '路径',
      progress: '进度',
      commandPreview: '命令预览',
      logOutput: '任务日志',
      waitingForLogOutput: '等待日志输出...',
      remuxCompletedNotificationTitle: 'Remux 已完成',
      remuxCompletedNotificationBody: (outputName: string) => `输出已就绪：${outputName}`,
    },
    app: {
      loginFailed: '登录失败。',
      scanFailed: '片源扫描失败。',
      bdinfoParseFailed: 'BDInfo 解析失败。',
      currentJobRunning: '已有转封装任务在运行，请等待其完成。',
      submitFailed: '启动转封装任务失败。',
      stopFailed: '停止转封装任务失败。',
    },
  },
  en: {
    layout: {
      appTitle: 'MKV Remux Tool',
      appSubtitle: 'Blu-ray remux workflow console',
      contextTitle: 'Current Session',
      contextLabels: {
        source: 'Source',
        playlist: 'Playlist',
        output: 'Output',
        task: 'Task',
      },
      localeToggle: '中文 / EN',
      backToScan: 'Back to Scan',
      viewActiveJob: 'View Active Job',
      shellNavAria: 'Workflow sections',
      buildTimeTitle: 'Build Time',
      buildTimeFallback: 'Not injected',
      stepNumbers: {
        scan: '01',
        bdinfo: '02',
        editor: '03',
        review: '04',
      },
      stepDescriptions: {
        scan: 'Detect input sources and choose a working disc.',
        bdinfo: 'Paste and validate required BDInfo text.',
        editor: 'Review titles, languages, defaults, and output naming.',
        review: 'Confirm the final track set and monitor remux execution.',
      },
      summaryLabels: {
        source: 'Selected Source',
        playlist: 'Playlist',
        output: 'Output',
        status: 'Task State',
      },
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
    },
    scan: {
      title: 'Scan Sources',
      subtitle: 'Extracted BDMV folders and ISO files are accepted as workflow input.',
      scanButton: 'Scan Sources',
      scanningButton: 'Scanning...',
      nextButton: 'Continue to BDInfo',
      empty: 'No sources yet. Run scan to discover BDMV folders or ISO images.',
      searchPlaceholder: 'Filter sources by name or path...',
      sortByModified: 'Sort: Latest Modified',
      sortByName: 'Sort: Name A-Z',
      noSearchMatches: 'No sources match the current filter.',
      columns: {
        select: 'Select',
        name: 'Name',
        type: 'Type',
        path: 'Path',
        size: 'Size',
        modified: 'Modified',
      },
      typeBDMV: 'BDMV Directory',
      typeISO: 'ISO File',
      selectSource: (name: string) => `Select ${name}`,
    },
    bdinfo: {
      title: 'Required BDInfo',
      description: 'Paste the BDInfo log. This step is required and cannot be skipped.',
      placeholder: 'Paste full BDInfo text here',
      sampleTitle: 'BDInfo Example',
      backButton: 'Back',
      submitButton: 'Parse BDInfo and Continue',
      submittingButton: 'Parsing...',
      resolvingHint: 'Inspecting playlist, Dolby Vision streams, and tracks via MakeMKV; large BDMV/ISO sources may take 10–60 seconds...',
    },
    editor: {
      title: 'Track Editor',
      titleLabel: 'Title',
      titleHint: 'Recommended: name + year, example: Nightcrawler.2014',
      videoTrackNameLabel: 'Video track name',
      videoSourceAttributes: 'Video source attributes',
      releaseGroupLabel: 'Release group',
      releaseGroupPlaceholder: 'e.g. CHD',
      releaseGroupHint: 'Optional; appended to the end of the filename, example: -CHD',
      liveFilenamePreview: 'Live filename preview',
      outputFilename: 'Output filename',
      resetFilenameButton: 'Reset to preview',
      filenameErrors: {
        empty: 'Output filename is required.',
        missing_extension: 'Output filename must end with .mkv and include a file name.',
        invalid_chars: 'Output filename cannot contain / \\ : * ? " < > | or end with a period.',
      },
      warningsHeading: 'Resolve Warnings',
      audioHeading: 'Audio',
      subtitlesHeading: 'Subtitles',
      recommendButton: 'Recommended',
      recommendAudio: 'Recommend audio tracks',
      recommendSubtitles: 'Recommend subtitle tracks',
      selectAll: 'Select All',
      deselectAll: 'Deselect All',
      noSubtitles: 'No subtitles found in this draft.',
      backButton: 'Back',
      nextButton: 'Continue to Review',
      columns: {
        drag: 'Move',
        id: 'ID',
        track: 'Track',
        language: 'Language',
        audioFormat: 'Audio Format',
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
      title: 'Review',
      description: 'Confirm metadata and start the remux.',
      source: 'Source',
      playlist: 'Playlist',
      filename: 'Filename',
      outputPath: 'Output path',
      dolbyVisionMergeEnabled: 'Dolby Vision merge enabled',
      yes: 'Yes',
      no: 'No',
      finalTrackList: 'Final Track List and Order',
      video: 'Video',
      audio: 'Audio',
      subtitle: 'Subtitle',
      defaultFlag: 'default',
      forcedFlag: 'forced',
      backButton: 'Back',
      startRemuxButton: 'Start Remux',
      startingRemuxButton: 'Starting Remux...',
      stopRemuxButton: 'Emergency Stop Remux',
      stoppingRemuxButton: 'Stopping Remux...',
      startNextRemuxButton: 'Start Next Remux',
      overwriteConflictTitle: 'Output File Already Exists',
      overwriteConflictHint: (path: string) => `Target already exists: ${path}. Confirming will overwrite the existing file and start remuxing.`,
      confirmOverwriteButton: 'Overwrite & Start Remux',
      cancelOverwriteButton: 'Cancel',
      monitorOnlyHint: 'Monitoring active background remux task without a local editable draft.',
      currentRemux: 'Current Remux',
      path: 'Path',
      progress: 'Progress',
      commandPreview: 'Command Preview',
      logOutput: 'Task Log',
      waitingForLogOutput: 'Waiting for log output...',
      remuxCompletedNotificationTitle: 'Remux completed',
      remuxCompletedNotificationBody: (outputName: string) => `Output ready: ${outputName}`,
    },
    app: {
      loginFailed: 'Login failed.',
      scanFailed: 'Source scan failed.',
      bdinfoParseFailed: 'BDInfo parse failed.',
      currentJobRunning: 'A remux is already running. Please wait for it to finish.',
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
