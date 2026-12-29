const ko = {
  search: "이름·ID·상태·최근 조건 검색",
  noMatches: "읽은 항목 중 검색 결과가 없습니다.",
  partial: "일부 목록만 읽었습니다. 수치와 마지막 관측은 읽은 항목 기준입니다.",
  noWorkload: "읽은 목록에서 Ready 상태의 workload 서버를 찾지 못했습니다.",
  noAttention: "읽은 목록에서 확인이 필요한 서버나 클러스터를 찾지 못했습니다.",
  counted: "읽은 항목 기준",
  sampleTitle: "첫 페이지에서 확인한 최근 작업",
  sample: (n: string) => `첫 페이지에서 확인한 작업 ${n}개를 접수 시각순으로 정렬했습니다. 다른 페이지에 더 최근 작업이 있을 수 있습니다.`,
  focus: "확인이 필요한 작업",
  focusHint: "실패·보류 목록의 첫 페이지에서 상태별 건수와 각 상태에서 가장 최근에 접수한 작업 하나를 표시합니다.",
  moreFailures: "실패·보류 목록을 일부만 읽었습니다. 필터가 적용된 작업 목록에서 더 확인합니다.",
  showMore: (n: string) => `다음 ${n}개 보기`,
  showing: (n: string, total: string) => `일치하는 ${total}개 중 ${n}개 표시`,
};

const en: typeof ko = {
  search: "Search by name, ID, phase or latest condition",
  noMatches: "No matches among the items read.",
  partial: "Some lists are incomplete. Counts and last seen reflect only the items read.",
  noWorkload: "No Ready workload server was found in the items read.",
  noAttention: "No server or cluster in the items read needs attention.",
  counted: "Loaded items only",
  sampleTitle: "Recent operations on the first page",
  sample: (n) => `Sorted ${n} operations from the first page by creation time. Other pages may contain newer operations.`,
  focus: "Operations needing attention",
  focusHint: "Counts by phase and the newest example in each phase on the first page of the attention list.",
  moreFailures: "Only part of the attention list was read. Open the filtered operations list for more.",
  showMore: (n) => `Show next ${n}`,
  showing: (n, total) => `Showing ${n} of ${total} matches`,
};

export const overviewCopy = { ko, en };
