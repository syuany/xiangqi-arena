#include <chrono>
#include <cmath>
#include <cstdint>
#include <cstdlib>
#include <iostream>
#include <string>
#include <thread>
#include <vector>

#include "xiangqi/ai/search_engine.h"
#include "xiangqi/ai/zobrist.h"
#include "xiangqi/battle/room_manager.h"
#include "xiangqi/common/std_timer_scheduler.h"
#include "xiangqi/engine/jieqi_logic.h"

namespace {

using xiangqi::BoardSnapshot;
using xiangqi::GameMode;
using xiangqi::JieqiLogic;
using xiangqi::Move;
using xiangqi::PieceType;
using xiangqi::Position;
using xiangqi::RoomConfig;
using xiangqi::RoomManager;
using xiangqi::RoomPlayer;
using xiangqi::Side;
using xiangqi::StdTimerScheduler;
using xiangqi::ai::Difficulty;
using xiangqi::ai::SearchConfig;
using xiangqi::ai::SearchEngine;
using xiangqi::ai::SearchOutput;
using xiangqi::ai::TranspositionTable;
using xiangqi::ai::TTEntry;
using xiangqi::ai::TTFlag;
using xiangqi::ai::TTStats;
using xiangqi::ai::ZobristHasher;

void CheckTrue(bool cond, const char* expr, int line) {
  if (!cond) {
    std::cerr << "[FAIL] ai_engine_test.cc:" << line
              << " assertion failed: " << expr << "\n";
    std::exit(1);
  }
}

#define CHECK(expr) CheckTrue((expr), #expr, __LINE__)

void TestZobristDeterminismAndTT() {
  const auto& hasher = ZobristHasher::Instance();

  JieqiLogic logic;
  const BoardSnapshot snap1 = logic.BuildSnapshot(Side::kRed);
  const uint64_t h1 = hasher.ComputeSnapshotHash(snap1);
  const uint64_t h2 = hasher.ComputeSnapshotHash(snap1);
  CHECK(h1 != 0);
  CHECK(h1 == h2);

  // Changing side to move must alter the hash.
  BoardSnapshot flipped_turn = snap1;
  flipped_turn.current_turn = Side::kBlack;
  CHECK(hasher.ComputeSnapshotHash(flipped_turn) != h1);

  // Moving a piece must alter the hash.
  const auto move_res = logic.ApplyMove(Side::kRed, Move{{6, 0}, {5, 0}});
  CHECK(move_res.ok);
  const BoardSnapshot snap2 = logic.BuildSnapshot(Side::kBlack);
  CHECK(hasher.ComputeSnapshotHash(snap2) != h1);

  // TranspositionTable basic Store/Probe and depth-preferred replacement.
  TranspositionTable tt(/*bucket_count=*/1024);
  TTEntry entry{};
  CHECK(!tt.Probe(h1, &entry));

  tt.Store(h1, /*score=*/150, /*depth=*/2, TTFlag::kLowerBound,
           Move{{6, 0}, {5, 0}});
  CHECK(tt.Probe(h1, &entry));
  CHECK(entry.valid);
  CHECK(entry.key == h1);
  CHECK(entry.score == 150);
  CHECK(entry.depth == 2);
  CHECK(entry.flag == TTFlag::kLowerBound);

  // Shallower store for same key should NOT overwrite deeper entry.
  tt.Store(h1, /*score=*/-99, /*depth=*/1, TTFlag::kExact,
           Move{{6, 2}, {5, 2}});
  CHECK(tt.Probe(h1, &entry));
  CHECK(entry.depth == 2);
  CHECK(entry.score == 150);

  // Deeper store for same key MUST overwrite.
  tt.Store(h1, /*score=*/220, /*depth=*/4, TTFlag::kExact,
           Move{{6, 4}, {5, 4}});
  CHECK(tt.Probe(h1, &entry));
  CHECK(entry.depth == 4);
  CHECK(entry.score == 220);
  CHECK(entry.flag == TTFlag::kExact);
  CHECK((entry.best_move.from == Position{6, 4}));

  const TTStats stats = tt.Stats();
  CHECK(stats.probes >= 4);
  CHECK(stats.hits >= 3);
  CHECK(stats.stores == 2);

  // Multi-threaded concurrent Store/Probe stress test (ASan/UBSan safety).
  std::vector<std::thread> workers;
  for (int t = 0; t < 4; ++t) {
    workers.emplace_back([&tt, t]() {
      for (int i = 0; i < 500; ++i) {
        const uint64_t k = static_cast<uint64_t>((t + 1) * 10007 + i * 31);
        tt.Store(k, i - 250, static_cast<int16_t>((i % 6) + 1), TTFlag::kExact,
                 Move{{6, 0}, {5, 0}});
        TTEntry out{};
        tt.Probe(k, &out);
      }
    });
  }
  for (auto& w : workers) w.join();

  tt.Clear();
  CHECK(!tt.Probe(h1, &entry));
}

void TestLegalMoveConsistencyWithJieqiLogic() {
  JieqiLogic logic;
  SearchEngine engine(/*tt_buckets=*/1 << 14);

  // Play 20 plies of real Jieqi using AI moves; verify 100% of generated moves
  // and AI-chosen moves pass JieqiLogic::ValidateMove.
  for (int ply = 0; ply < 20 && !logic.IsGameOver(); ++ply) {
    const Side turn = logic.CurrentTurn();
    const BoardSnapshot snap = logic.BuildSnapshot(turn);

    const std::vector<Move> moves =
        SearchEngine::GenerateLegalMoves(snap, turn);
    CHECK(!moves.empty());
    for (const Move& mv : moves) {
      std::string reason;
      const bool valid = logic.ValidateMove(turn, mv, &reason);
      if (!valid) {
        std::cerr << "Illegal move generated at ply " << ply << ": ("
                  << mv.from.row << "," << mv.from.col << ")->(" << mv.to.row
                  << "," << mv.to.col << ") reason=" << reason << "\n";
      }
      CHECK(valid);
    }

    SearchConfig cfg{};
    cfg.difficulty = (ply % 3 == 0) ? Difficulty::kEasy
                                    : (ply % 3 == 1 ? Difficulty::kMedium
                                                    : Difficulty::kMaster);
    cfg.time_budget_ms = 120;
    cfg.worker_threads = 2;

    const SearchOutput out = engine.ComputeBestMove(snap, turn, cfg);
    CHECK(out.best_move.from.IsValidXiangqi());
    CHECK(out.best_move.to.IsValidXiangqi());
    CHECK(out.nodes_searched > 0);
    CHECK(out.winrate_estimate >= 0.0f && out.winrate_estimate <= 1.0f);

    std::string reason;
    CHECK(logic.ValidateMove(turn, out.best_move, &reason));
    const auto res = logic.ApplyMove(turn, out.best_move);
    CHECK(res.ok);
  }
}

void TestTacticalCaptureFreeChariot() {
  JieqiLogic logic;
  // Red Chariot at (5,4) can safely capture an undefended Black Chariot at
  // (5,7); Generals sit on different files.
  logic.LoadCustomBoard(
      {
          {.side = Side::kRed, .real_type = PieceType::kGeneral, .pos = {9, 4}},
          {.side = Side::kBlack,
           .real_type = PieceType::kGeneral,
           .pos = {0, 3}},
          {.side = Side::kRed, .real_type = PieceType::kChariot, .pos = {5, 4}},
          {.side = Side::kBlack,
           .real_type = PieceType::kChariot,
           .pos = {5, 7}},
          {.side = Side::kBlack,
           .real_type = PieceType::kSoldier,
           .pos = {3, 0}},
      },
      Side::kRed);

  const BoardSnapshot snap = logic.BuildSnapshot(Side::kRed);
  SearchEngine engine(/*tt_buckets=*/1 << 14);

  for (Difficulty diff : {Difficulty::kMedium, Difficulty::kMaster}) {
    SearchConfig cfg{};
    cfg.difficulty = diff;
    cfg.time_budget_ms = 400;
    cfg.worker_threads = 4;

    const SearchOutput out = engine.ComputeBestMove(snap, Side::kRed, cfg);
    CHECK((out.best_move.from == Position{5, 4}));
    CHECK((out.best_move.to == Position{5, 7}));
    CHECK(out.winrate_estimate > 0.7f);
    CHECK(logic.ValidateMove(Side::kRed, out.best_move));
  }
}

void TestTacticalMateInOne() {
  JieqiLogic logic;
  // Classic double-chariot checkmate in 1:
  // Black General at (0,4), Red Chariot 1 at (1,0) seals row 1, Red Chariot 2
  // at (2,8) mates immediately via (2,8) -> (0,8).
  logic.LoadCustomBoard(
      {
          {.side = Side::kRed, .real_type = PieceType::kGeneral, .pos = {9, 3}},
          {.side = Side::kBlack,
           .real_type = PieceType::kGeneral,
           .pos = {0, 4}},
          {.side = Side::kRed, .real_type = PieceType::kChariot, .pos = {1, 0}},
          {.side = Side::kRed, .real_type = PieceType::kChariot, .pos = {2, 8}},
      },
      Side::kRed);

  const BoardSnapshot snap = logic.BuildSnapshot(Side::kRed);
  SearchEngine engine(/*tt_buckets=*/1 << 14);

  for (Difficulty diff :
       {Difficulty::kEasy, Difficulty::kMedium, Difficulty::kMaster}) {
    SearchConfig cfg{};
    cfg.difficulty = diff;
    cfg.time_budget_ms = 400;
    cfg.worker_threads = 4;

    const SearchOutput out = engine.ComputeBestMove(snap, Side::kRed, cfg);
    CHECK(logic.ValidateMove(Side::kRed, out.best_move));

    // Verify the chosen move actually delivers checkmate on a fresh copy.
    JieqiLogic verify = logic;
    const auto res = verify.ApplyMove(Side::kRed, out.best_move);
    CHECK(res.ok);
    CHECK(res.game_over);
    CHECK(res.winner == Side::kRed);
    CHECK(out.winrate_estimate > 0.95f);
  }
}

void TestAllDifficultiesAndTimeBudget() {
  JieqiLogic logic;
  const BoardSnapshot snap = logic.BuildSnapshot(Side::kRed);
  SearchEngine engine(/*tt_buckets=*/1 << 15);

  for (Difficulty diff :
       {Difficulty::kEasy, Difficulty::kMedium, Difficulty::kMaster}) {
    SearchConfig cfg{};
    cfg.difficulty = diff;
    cfg.time_budget_ms = 300;
    cfg.worker_threads = 4;

    const auto t0 = std::chrono::steady_clock::now();
    const SearchOutput out = engine.ComputeBestMove(snap, Side::kRed, cfg);
    const auto wall_ms = std::chrono::duration_cast<std::chrono::milliseconds>(
                             std::chrono::steady_clock::now() - t0)
                             .count();

    CHECK(logic.ValidateMove(Side::kRed, out.best_move));
    CHECK(out.search_depth >= 1);
    CHECK(out.nodes_searched > 0);
    CHECK(out.winrate_estimate >= 0.0f && out.winrate_estimate <= 1.0f);
    // Allow generous slack for Debug + ASan CI runners while ensuring the
    // engine does not hang past its time budget.
    CHECK(wall_ms < 2500);
  }
}

void TestDynamicHiddenExpectedValueAndWinrate() {
  SearchEngine engine(/*tt_buckets=*/1 << 12);

  // Symmetric starting Jieqi board should evaluate near 0 cp (~0.50 winrate).
  JieqiLogic start_logic;
  const BoardSnapshot start_snap = start_logic.BuildSnapshot(Side::kRed);
  const float start_wr = engine.EvaluateWinrate(start_snap);
  CHECK(std::fabs(start_wr - 0.5f) < 0.05f);

  // Dynamic pool inference check: compare two boards with identical hidden
  // pieces, except in board B Red's 2 Chariots were already captured (so Red's
  // remaining hidden pool has lower expected value than Black's!).
  BoardSnapshot snap_equal{};
  snap_equal.mode = GameMode::kJieqi;
  snap_equal.current_turn = Side::kRed;
  snap_equal.pieces = {
      {1, Side::kRed, PieceType::kGeneral, false, Position{9, 4}},
      {2, Side::kBlack, PieceType::kGeneral, false, Position{0, 3}},
      {3, Side::kRed, PieceType::kHidden, true, Position{6, 0}},
      {4, Side::kBlack, PieceType::kHidden, true, Position{3, 0}},
  };

  BoardSnapshot snap_red_depleted = snap_equal;
  // black_captured = Red pieces captured by Black (both Red Chariots gone!).
  snap_red_depleted.black_captured = {PieceType::kChariot, PieceType::kChariot};

  const int32_t cp_equal = engine.EvaluateCentipawns(snap_equal);
  const int32_t cp_depleted = engine.EvaluateCentipawns(snap_red_depleted);
  CHECK(cp_depleted < cp_equal);

  // Large material advantage -> Red winrate clearly > 0.80.
  BoardSnapshot snap_red_ahead{};
  snap_red_ahead.mode = GameMode::kJieqi;
  snap_red_ahead.pieces = {
      {1, Side::kRed, PieceType::kGeneral, false, Position{9, 4}},
      {2, Side::kBlack, PieceType::kGeneral, false, Position{0, 3}},
      {3, Side::kRed, PieceType::kChariot, false, Position{5, 4}},
  };
  CHECK(engine.EvaluateWinrate(snap_red_ahead) > 0.80f);
}

void TestRoomSanitizedSnapshotAIFlow() {
  StdTimerScheduler scheduler;
  RoomManager manager(&scheduler);

  RoomPlayer red{};
  red.uid = 1001;
  red.nickname = "Player";
  red.side = Side::kRed;

  RoomPlayer black{};
  black.uid = 90001;
  black.nickname = "AI_Master";
  black.side = Side::kBlack;
  black.is_bot = true;

  auto room = manager.CreateRoom("room_ai_smoke", "match_ai_smoke",
                                 GameMode::kJieqi, red, black, RoomConfig{});
  CHECK(room != nullptr);

  SearchEngine engine(/*tt_buckets=*/1 << 14);
  SearchConfig cfg{};
  cfg.difficulty = Difficulty::kMaster;
  cfg.time_budget_ms = 250;
  cfg.worker_threads = 2;

  // Red (AI-driven here) computes move strictly from FullSnapshotFor(0).
  const auto snap_red = room->FullSnapshotFor(0);
  const SearchOutput out_red =
      engine.ComputeBestMove(snap_red.board, Side::kRed, cfg);
  const auto res_red = room->SubmitMove(red.uid, out_red.best_move);
  CHECK(res_red.ok);

  // Black AI replies strictly from FullSnapshotFor(0).
  const auto snap_black = room->FullSnapshotFor(0);
  const SearchOutput out_black =
      engine.ComputeBestMove(snap_black.board, Side::kBlack, cfg);
  const auto res_black = room->SubmitMove(black.uid, out_black.best_move);
  CHECK(res_black.ok);

  manager.RemoveRoom("room_ai_smoke");
}

void TestMasterHiddenTacticsAndCrossModeTTIsolation() {
  // 1. Mixed board WITH hidden pieces so kMaster runs multi-threaded
  // determinized root-parallel search (d >= 3 PVS aggregation). Red's revealed
  // Chariot at (5,4) can capture an undefended Black Chariot at (5,7); verify
  // fail-soft quiescence + upper-bound clamping never lets blunders pollute
  // aggregation.
  JieqiLogic mixed_logic;
  mixed_logic.LoadCustomBoard(
      {
          {.side = Side::kRed, .real_type = PieceType::kGeneral, .pos = {9, 3}},
          {.side = Side::kBlack,
           .real_type = PieceType::kGeneral,
           .pos = {0, 5}},
          {.side = Side::kRed, .real_type = PieceType::kChariot, .pos = {5, 4}},
          {.side = Side::kBlack,
           .real_type = PieceType::kChariot,
           .pos = {5, 7}},
          {.side = Side::kRed,
           .real_type = PieceType::kSoldier,
           .initial_slot_type = PieceType::kChariot,
           .is_hidden = true,
           .pos = {9, 0}},
          {.side = Side::kBlack,
           .real_type = PieceType::kAdvisor,
           .initial_slot_type = PieceType::kSoldier,
           .is_hidden = true,
           .pos = {3, 0}},
      },
      Side::kRed);

  // Reuse ONE SearchEngine across kMedium (expectation mode), kMaster
  // (determinized mode), and a fully revealed board to verify zero TT
  // cross-mode pollution between uncertain hidden flips and real pieces.
  SearchEngine shared_engine(/*tt_buckets=*/1 << 14);
  const BoardSnapshot mixed_snap = mixed_logic.BuildSnapshot(Side::kRed);

  SearchConfig med_cfg{};
  med_cfg.difficulty = Difficulty::kMedium;
  med_cfg.time_budget_ms = 250;
  const SearchOutput med_out =
      shared_engine.ComputeBestMove(mixed_snap, Side::kRed, med_cfg);
  CHECK((med_out.best_move.from == Position{5, 4}));
  CHECK((med_out.best_move.to == Position{5, 7}));

  SearchConfig master_cfg{};
  master_cfg.difficulty = Difficulty::kMaster;
  master_cfg.time_budget_ms = 350;
  master_cfg.worker_threads = 4;
  const SearchOutput master_out =
      shared_engine.ComputeBestMove(mixed_snap, Side::kRed, master_cfg);
  CHECK((master_out.best_move.from == Position{5, 4}));
  CHECK((master_out.best_move.to == Position{5, 7}));
  CHECK(master_out.winrate_estimate > 0.7f);

  // Now search a fully revealed board where (9,0) IS a real revealed Chariot
  // (after expectation mode may have populated TT entries with
  // uncertain_identity moves from the same slot) and verify it still captures a
  // free Black Chariot.
  JieqiLogic revealed_logic;
  revealed_logic.LoadCustomBoard(
      {
          {.side = Side::kRed, .real_type = PieceType::kGeneral, .pos = {9, 4}},
          {.side = Side::kBlack,
           .real_type = PieceType::kGeneral,
           .pos = {0, 3}},
          {.side = Side::kRed, .real_type = PieceType::kChariot, .pos = {9, 0}},
          {.side = Side::kBlack,
           .real_type = PieceType::kChariot,
           .pos = {4, 0}},
      },
      Side::kRed);
  const BoardSnapshot rev_snap = revealed_logic.BuildSnapshot(Side::kRed);
  const SearchOutput rev_out =
      shared_engine.ComputeBestMove(rev_snap, Side::kRed, med_cfg);
  CHECK((rev_out.best_move.from == Position{9, 0}));
  CHECK((rev_out.best_move.to == Position{4, 0}));
}

}  // namespace

int main() {
  TestZobristDeterminismAndTT();
  TestLegalMoveConsistencyWithJieqiLogic();
  TestTacticalCaptureFreeChariot();
  TestTacticalMateInOne();
  TestAllDifficultiesAndTimeBudget();
  TestDynamicHiddenExpectedValueAndWinrate();
  TestRoomSanitizedSnapshotAIFlow();
  TestMasterHiddenTacticsAndCrossModeTTIsolation();

  std::cout << "[PASS] ai_engine_test: all 8 AI engine, Zobrist TT, tactical "
               "& multithreaded determinization suites passed!\n";
  return 0;
}
