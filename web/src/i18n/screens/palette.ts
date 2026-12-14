// Messages for SC-09 command palette (shell).
// Keys start with one of PREFIXES so screens never collide; messages.test.ts
// checks that. Add a key to `ko` first; TypeScript then requires it in `en`.
export const PREFIXES = ["palette."] as const;

const ko = {
  "palette.trigger": "검색·이동",
  "palette.title": "명령 팔레트",
  "palette.description": "화면과 서버·클러스터·프로젝트·앱·작업을 이름으로 찾아 이동합니다. 조회만 하며 변경하지 않습니다.",
  "palette.inputLabel": "이동할 화면이나 대상 이름",
  "palette.placeholder": "화면이나 이름으로 찾기",
  "palette.listLabel": "검색 결과",
  "palette.group.recent": "최근 방문",
  "palette.group.screen": "화면",
  "palette.group.server": "서버",
  "palette.group.cluster": "클러스터",
  "palette.group.project": "프로젝트",
  "palette.group.environment": "환경",
  "palette.group.app": "앱",
  "palette.group.operation": "작업",
  "palette.loading": "조직의 서버·프로젝트·앱·작업을 읽는 중입니다.",
  "palette.empty": "「{query}」와 맞는 항목이 없습니다.",
  "palette.emptyNoQuery": "표시할 항목이 없습니다.",
  "palette.results": "검색 결과 {count}개",
  "palette.more": "{count}개 더 있습니다. 검색어를 더 입력하면 좁혀집니다.",
  "palette.partial": "항목이 많아 앞쪽 일부만 찾습니다.",
  "palette.loadFailed": "{kinds} 목록을 읽지 못했습니다. 읽은 항목만 찾습니다.",
  "palette.retry": "다시 시도",
  "palette.hintMove": "이동",
  "palette.hintOpen": "열기",
  "palette.hintClose": "닫기",
  "palette.openIn": "{name} 열기",
} as const;

const en: Record<keyof typeof ko, string> = {
  "palette.trigger": "Search and go to",
  "palette.title": "Command palette",
  "palette.description":
    "Find screens and servers, clusters, projects, apps and operations by name, and go to them. It only navigates; it changes nothing.",
  "palette.inputLabel": "Screen or object name to go to",
  "palette.placeholder": "Search screens and names",
  "palette.listLabel": "Results",
  "palette.group.recent": "Recently visited",
  "palette.group.screen": "Screens",
  "palette.group.server": "Servers",
  "palette.group.cluster": "Clusters",
  "palette.group.project": "Projects",
  "palette.group.environment": "Environments",
  "palette.group.app": "Apps",
  "palette.group.operation": "Operations",
  "palette.loading": "Reading the organization's servers, projects, apps and operations.",
  "palette.empty": "Nothing matches “{query}”.",
  "palette.emptyNoQuery": "There is nothing to show.",
  "palette.results": "{count} results",
  "palette.more": "{count} more. Type more to narrow them down.",
  "palette.partial": "There are many items, so only the first ones are searched.",
  "palette.loadFailed": "Could not read the {kinds} lists. Only what was read is searched.",
  "palette.retry": "Try again",
  "palette.hintMove": "move",
  "palette.hintOpen": "open",
  "palette.hintClose": "close",
  "palette.openIn": "Open {name}",
};

export const messages = { ko, en };
