import { type Ref, computed, onBeforeUnmount, ref } from 'vue';
import type {
  BoardRenderer,
  UndoMoveItem,
  UndoReviveItem,
} from '../game/boardRenderer';
import {
  MAX_REPLAY_IMPORT_BYTES,
  type ReplayFrame,
  type SavedReplay,
  type StepAnalysis,
  deleteUserReplay,
  loadUserReplays,
  parseImportedReplayJson,
  saveUserReplay,
  updateReplayStepAnalysis,
} from '../game/replayStorage';
import { soundEngine } from '../game/sound';
import {
  type AnalyzeResp,
  CmdId,
  GameMode,
  type Move,
} from '../game/types';

export interface UseReplayDeps {
  myUid: Ref<number>;
  loggedIn: Ref<boolean>;
  isInPlayingMatch: Ref<boolean>;
  hasActiveRoom: Ref<boolean>;
  hasSnapshot: () => boolean;
  isInGameView: () => boolean;
  getActiveRoomId: () => string;
  hasLobbyOrSnapshot: () => boolean;
  ensureLoggedIn: () => boolean;
  ensureAssetsPreloaded: (
    extraWait?: Promise<void>,
    onRetry?: () => Promise<void>,
  ) => Promise<boolean>;
  showToast: (msg: string) => void;
  sendWs: (cmd: number, payload: unknown) => void;
  isWsOpen: () => boolean;
  getRenderer: () => BoardRenderer | null;
  redrawBoard: () => void;
  onBeforeEnterReplay: () => void;
  enterGameLobby: () => void;
  goJieqiLobby: () => void;
}

export function useReplay(deps: UseReplayDeps) {
  let unmounted = false;

  const savedReplays = ref<SavedReplay[]>([]);
  const activeGameFrames = ref<ReplayFrame[]>([]);
  const activeReplay = ref<SavedReplay | null>(null);
  const replayStepIndex = ref(0);
  const isAnalyzingStep = ref(false);
  const isBatchAnalyzing = ref(false);
  const analyzingStepIndex = ref<number | null>(null);
  let batchAnalyzeCancelled = false;

  let pendingAnalyzeWaiter: {
    requestId: string;
    resolve: (res: StepAnalysis | null) => void;
  } | null = null;

  const currentReplayFrame = computed<ReplayFrame | null>(() => {
    if (!activeReplay.value) return null;
    const idx = Math.max(
      0,
      Math.min(replayStepIndex.value, activeReplay.value.frames.length - 1),
    );
    return activeReplay.value.frames[idx] ?? null;
  });

  const currentReplayNextMove = computed<Move | null>(() => {
    if (!activeReplay.value) return null;
    return activeReplay.value.frames[replayStepIndex.value + 1]?.move ?? null;
  });

  const currentReplayAnalysis = computed<StepAnalysis | null>(() => {
    if (!activeReplay.value) return null;
    return activeReplay.value.analysis?.[replayStepIndex.value] ?? null;
  });

  const replayTotalAnalyzableSteps = computed<number>(() => {
    if (!activeReplay.value) return 0;
    return Math.max(0, activeReplay.value.frames.length - 1);
  });

  const replayAnalyzedCount = computed<number>(() => {
    const replay = activeReplay.value;
    if (!replay || !replay.analysis) return 0;
    const total = Math.max(0, replay.frames.length - 1);
    let count = 0;
    for (let i = 0; i < total; i++) {
      if (replay.analysis[i]) {
        count += 1;
      }
    }
    return count;
  });

  const replayAnalysisPercent = computed<number>(() => {
    const total = replayTotalAnalyzableSteps.value;
    if (total <= 0) return 0;
    return Math.min(100, Math.round((replayAnalyzedCount.value / total) * 100));
  });

  function loadSavedReplaysForUser(uid: number): void {
    savedReplays.value = loadUserReplays(uid);
  }

  function clearSavedReplays(): void {
    savedReplays.value = [];
  }

  function saveCompletedReplay(replay: SavedReplay): void {
    savedReplays.value = saveUserReplay(replay);
  }

  function stopBatchAnalysis(): void {
    const hadInflight =
      isBatchAnalyzing.value ||
      isAnalyzingStep.value ||
      pendingAnalyzeWaiter !== null;
    const inflightReqId = pendingAnalyzeWaiter?.requestId ?? '';
    batchAnalyzeCancelled = true;
    isBatchAnalyzing.value = false;
    isAnalyzingStep.value = false;
    analyzingStepIndex.value = null;
    if (pendingAnalyzeWaiter) {
      const waiter = pendingAnalyzeWaiter;
      pendingAnalyzeWaiter = null;
      waiter.resolve(null);
    }
    if (hadInflight && deps.isWsOpen() && deps.loggedIn.value) {
      deps.sendWs(CmdId.ANALYZE_CANCEL_REQ, {
        request_id: inflightReqId,
      });
    }
  }

  async function enterReplay(replay: SavedReplay): Promise<void> {
    if (deps.isInPlayingMatch.value) {
      deps.showToast('对局进行中，请先结束当前对局再复盘');
      return;
    }
    const assetsOk = await deps.ensureAssetsPreloaded(undefined, () =>
      enterReplay(replay),
    );
    if (unmounted || !assetsOk) return;
    if (deps.isInPlayingMatch.value) {
      deps.showToast('对局进行中，请先结束当前对局再复盘');
      return;
    }
    const activeRoomId = deps.getActiveRoomId();
    if (activeRoomId && deps.isWsOpen()) {
      deps.sendWs(CmdId.LEAVE_ROOM_REQ, { room_id: activeRoomId });
    }
    deps.onBeforeEnterReplay();
    stopBatchAnalysis();
    activeReplay.value = {
      ...replay,
      analysis: { ...(replay.analysis || {}) },
    };
    replayStepIndex.value = 0;
    deps.enterGameLobby();
    deps.getRenderer()?.cancelAnimations();
    deps.redrawBoard();
  }

  function clearReplayState(): void {
    if (!activeReplay.value) return;
    stopBatchAnalysis();
    activeReplay.value = null;
    replayStepIndex.value = 0;
    deps.getRenderer()?.cancelAnimations();
  }

  function exitReplay(): void {
    if (!activeReplay.value) return;
    clearReplayState();
    deps.redrawBoard();
    if (
      !deps.hasActiveRoom.value &&
      !deps.hasSnapshot() &&
      deps.isInGameView()
    ) {
      deps.goJieqiLobby();
    }
  }

  function setReplayStep(step: number, animate = true): void {
    if (!activeReplay.value) return;
    const frames = activeReplay.value.frames;
    const maxStep = Math.max(0, frames.length - 1);
    const prevStep = replayStepIndex.value;
    const nextStep = Math.max(0, Math.min(step, maxStep));
    if (nextStep === prevStep) return;

    const delta = nextStep - prevStep;
    const prevFrame = frames[prevStep];
    const nextFrame = frames[nextStep];
    const renderer = deps.getRenderer();
    replayStepIndex.value = nextStep;

    if (
      animate &&
      renderer &&
      prevFrame &&
      nextFrame &&
      delta === 1 &&
      nextFrame.move
    ) {
      const move = nextFrame.move;
      const movedPiece = nextFrame.pieces.find(
        (p) => p.row === move.to.row && p.col === move.to.col,
      );
      const prevPieceAtFrom = prevFrame.pieces.find(
        (p) => p.row === move.from.row && p.col === move.from.col,
      );
      const capturedPiece =
        prevFrame.pieces.find(
          (p) => p.row === move.to.row && p.col === move.to.col,
        ) ?? null;
      if (movedPiece) {
        const revealed = Boolean(
          nextFrame.revealed ??
            (prevPieceAtFrom?.is_hidden && !movedPiece.is_hidden),
        );
        const captured = Boolean(nextFrame.captured ?? capturedPiece !== null);
        if (captured) {
          soundEngine.playCapture();
        } else if (revealed) {
          soundEngine.playFlip();
        } else {
          soundEngine.playMove();
        }
        renderer.cancelAnimations();
        renderer.animateMove({
          from: move.from,
          to: move.to,
          side: movedPiece.side,
          finalType: movedPiece.type,
          revealed,
          finalIsHidden: movedPiece.is_hidden,
          captured,
          capturedPiece,
        });
      } else {
        soundEngine.playMove();
        renderer.cancelAnimations();
      }
    } else if (
      animate &&
      renderer &&
      prevFrame &&
      nextFrame &&
      delta === -1 &&
      prevFrame.move
    ) {
      soundEngine.playMove();
      const undoneMove = prevFrame.move;
      const pieceBeforeUndo = prevFrame.pieces.find(
        (p) => p.row === undoneMove.to.row && p.col === undoneMove.to.col,
      );
      const pieceAfterUndo = nextFrame.pieces.find(
        (p) => p.row === undoneMove.from.row && p.col === undoneMove.from.col,
      );
      const revivedPiece = nextFrame.pieces.find(
        (p) => p.row === undoneMove.to.row && p.col === undoneMove.to.col,
      );
      const undoMoves: UndoMoveItem[] = [];
      const undoRevived: UndoReviveItem[] = [];
      if (pieceBeforeUndo && pieceAfterUndo) {
        undoMoves.push({
          from: undoneMove.to,
          to: undoneMove.from,
          side: pieceAfterUndo.side,
          beforeType: pieceBeforeUndo.type,
          beforeIsHidden: pieceBeforeUndo.is_hidden,
          afterType: pieceAfterUndo.type,
          afterIsHidden: pieceAfterUndo.is_hidden,
          rehide: !pieceBeforeUndo.is_hidden && pieceAfterUndo.is_hidden,
        });
      }
      if (revivedPiece) {
        undoRevived.push({ piece: { ...revivedPiece } });
      }
      if (undoMoves.length > 0 || undoRevived.length > 0) {
        renderer.animateUndo({ moves: undoMoves, revived: undoRevived });
      } else {
        renderer.cancelAnimations();
      }
    } else {
      renderer?.cancelAnimations();
    }

    deps.redrawBoard();
  }

  async function handleReplayFileChange(ev: Event): Promise<void> {
    const input = ev.target as HTMLInputElement | null;
    const file = input?.files?.[0];
    if (input) {
      input.value = '';
    }
    if (!file) return;
    if (file.size > MAX_REPLAY_IMPORT_BYTES) {
      deps.showToast('棋谱文件过大（最大支持 2MB）');
      return;
    }
    if (deps.isInPlayingMatch.value) {
      deps.showToast('对局进行中，请先结束当前对局再导入复盘');
      return;
    }
    try {
      const rawText = await file.text();
      if (unmounted) return;
      if (deps.isInPlayingMatch.value) {
        deps.showToast('对局进行中，请先结束当前对局再导入复盘');
        return;
      }
      const result = parseImportedReplayJson(
        rawText,
        deps.myUid.value,
        file.name,
      );
      if (!result.ok) {
        deps.showToast(result.error);
        return;
      }
      if (deps.myUid.value > 0) {
        savedReplays.value = saveUserReplay(result.replay);
      }
      await enterReplay(result.replay);
      if (!unmounted && activeReplay.value?.id === result.replay.id) {
        deps.showToast('棋谱导入成功');
      }
    } catch {
      if (!unmounted) {
        deps.showToast('读取棋谱文件失败，请重试');
      }
    }
  }

  function handleDeleteReplay(replayId: string): void {
    if (deps.myUid.value <= 0) return;
    if (activeReplay.value?.id === replayId) {
      exitReplay();
    }
    savedReplays.value = deleteUserReplay(deps.myUid.value, replayId);
    deps.showToast('已删除该条复盘记录');
  }

  function requestStepAnalysis(
    replay: SavedReplay,
    stepIdx: number,
  ): Promise<StepAnalysis | null> {
    const frame = replay.frames[stepIdx];
    if (!frame || !deps.isWsOpen() || !deps.loggedIn.value) {
      return Promise.resolve(null);
    }
    const requestId = `ana-${replay.id}-${stepIdx}-${Date.now()}`;
    return new Promise((resolve) => {
      let settled = false;
      const finish = (res: StepAnalysis | null): void => {
        if (settled) return;
        settled = true;
        window.clearTimeout(timer);
        if (pendingAnalyzeWaiter?.requestId === requestId) {
          pendingAnalyzeWaiter = null;
        }
        isAnalyzingStep.value = false;
        resolve(res);
      };
      const timer = window.setTimeout(() => finish(null), 6_000);
      pendingAnalyzeWaiter = { requestId, resolve: finish };
      isAnalyzingStep.value = true;
      deps.sendWs(CmdId.ANALYZE_REQ, {
        request_id: requestId,
        mode: GameMode.JIEQI,
        current_turn: frame.turn,
        pieces: frame.pieces,
      });
    });
  }

  async function analyzeWholeReplay(): Promise<void> {
    if (!activeReplay.value || isBatchAnalyzing.value) return;
    if (!deps.ensureLoggedIn()) return;
    const replay = activeReplay.value;
    const totalStepsToAnalyze = Math.max(0, replay.frames.length - 1);
    if (totalStepsToAnalyze === 0) {
      deps.showToast('暂无可分析的走法');
      return;
    }
    isBatchAnalyzing.value = true;
    batchAnalyzeCancelled = false;
    const attemptedFailed = new Set<number>();
    let pausedByDisconnect = false;

    const pickNextStepIndex = (): number | null => {
      const curReplay = activeReplay.value;
      if (!curReplay || curReplay.id !== replay.id) return null;
      const analysisMap = curReplay.analysis ?? {};
      // Prioritize the ply currently viewed by the user so they get instant feedback while browsing.
      const viewedIdx = replayStepIndex.value;
      if (
        viewedIdx >= 0 &&
        viewedIdx < totalStepsToAnalyze &&
        !analysisMap[viewedIdx] &&
        !attemptedFailed.has(viewedIdx)
      ) {
        return viewedIdx;
      }
      for (let idx = 0; idx < totalStepsToAnalyze; idx++) {
        if (!analysisMap[idx] && !attemptedFailed.has(idx)) {
          return idx;
        }
      }
      return null;
    };

    try {
      while (!batchAnalyzeCancelled && !unmounted) {
        if (!deps.isWsOpen() || !deps.loggedIn.value) {
          pausedByDisconnect = true;
          break;
        }
        const nextIdx = pickNextStepIndex();
        if (
          nextIdx === null ||
          !activeReplay.value ||
          activeReplay.value.id !== replay.id
        ) {
          break;
        }
        analyzingStepIndex.value = nextIdx;
        const res = await requestStepAnalysis(activeReplay.value, nextIdx);
        if (
          batchAnalyzeCancelled ||
          unmounted ||
          !activeReplay.value ||
          activeReplay.value.id !== replay.id
        ) {
          break;
        }
        if (!res && (!deps.isWsOpen() || !deps.loggedIn.value)) {
          pausedByDisconnect = true;
          break;
        }
        if (res) {
          activeReplay.value = {
            ...activeReplay.value,
            analysis: {
              ...(activeReplay.value.analysis || {}),
              [nextIdx]: res,
            },
          };
          savedReplays.value = updateReplayStepAnalysis(
            deps.myUid.value,
            replay.id,
            nextIdx,
            res,
          );
          if (replayStepIndex.value === nextIdx) {
            deps.redrawBoard();
          }
        } else {
          attemptedFailed.add(nextIdx);
        }
      }
      if (
        !batchAnalyzeCancelled &&
        !unmounted &&
        activeReplay.value?.id === replay.id
      ) {
        if (pausedByDisconnect) {
          deps.showToast('连接已断开，分析已暂停');
        } else if (attemptedFailed.size > 0) {
          deps.showToast('部分局面分析失败，可点击继续分析重试');
        } else {
          deps.showToast('整局 AI 逐手分析完成');
        }
      }
    } finally {
      isBatchAnalyzing.value = false;
      analyzingStepIndex.value = null;
    }
  }

  function handleAnalyzeResp(resp: AnalyzeResp): void {
    const analysis: StepAnalysis = {
      from: { ...resp.from },
      to: { ...resp.to },
      winrateEstimate: resp.winrate_estimate,
    };
    if (
      pendingAnalyzeWaiter &&
      (!resp.request_id || resp.request_id === pendingAnalyzeWaiter.requestId)
    ) {
      const waiter = pendingAnalyzeWaiter;
      pendingAnalyzeWaiter = null;
      waiter.resolve(analysis);
    }
  }

  function handleAnalyzeError(): void {
    isAnalyzingStep.value = false;
    if (pendingAnalyzeWaiter) {
      const waiter = pendingAnalyzeWaiter;
      pendingAnalyzeWaiter = null;
      waiter.resolve(null);
    }
  }

  onBeforeUnmount(() => {
    unmounted = true;
    stopBatchAnalysis();
  });

  return {
    savedReplays,
    activeGameFrames,
    activeReplay,
    replayStepIndex,
    isAnalyzingStep,
    isBatchAnalyzing,
    analyzingStepIndex,
    currentReplayFrame,
    currentReplayNextMove,
    currentReplayAnalysis,
    replayTotalAnalyzableSteps,
    replayAnalyzedCount,
    replayAnalysisPercent,
    loadSavedReplaysForUser,
    clearSavedReplays,
    saveCompletedReplay,
    enterReplay,
    clearReplayState,
    exitReplay,
    setReplayStep,
    handleReplayFileChange,
    handleDeleteReplay,
    analyzeWholeReplay,
    stopBatchAnalysis,
    handleAnalyzeResp,
    handleAnalyzeError,
  };
}
