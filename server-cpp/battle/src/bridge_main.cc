#include <algorithm>
#include <cstdint>
#include <iostream>
#include <mutex>
#include <nlohmann/json.hpp>
#include <string>

#include "xiangqi/ai/search_engine.h"
#include "xiangqi/battle/room_manager.h"
#include "xiangqi/common/std_timer_scheduler.h"

namespace {

using Json = nlohmann::json;

std::string GetString(const Json& obj, const char* key,
                      const std::string& def = "") {
  const auto it = obj.find(key);
  if (it == obj.end() || !it->is_string()) {
    return def;
  }
  return it->get<std::string>();
}

int64_t GetInt(const Json& obj, const char* key, int64_t def = 0) {
  const auto it = obj.find(key);
  if (it == obj.end() || !it->is_number_integer()) {
    return def;
  }
  return it->get<int64_t>();
}

bool GetBool(const Json& obj, const char* key, bool def = false) {
  const auto it = obj.find(key);
  if (it == obj.end() || !it->is_boolean()) {
    return def;
  }
  return it->get<bool>();
}

Json BuildSnapshotJson(const xiangqi::RoomSnapshotView& view) {
  Json pieces = Json::array();
  for (const auto& p : view.board.pieces) {
    // 防透视最终兜底：未翻暗子一律序列化为 PieceType::kHidden (1)
    const int vis_type = p.is_hidden
                             ? static_cast<int>(xiangqi::PieceType::kHidden)
                             : static_cast<int>(p.visible_type);
    pieces.push_back(Json{
        {"piece_id", p.piece_id},
        {"side", static_cast<int>(p.side)},
        {"type", vis_type},
        {"is_hidden", p.is_hidden},
        {"row", p.pos.row},
        {"col", p.pos.col},
    });
  }

  Json red_captured = Json::array();
  for (const auto pt : view.board.red_captured) {
    red_captured.push_back(static_cast<int>(pt));
  }

  Json red_captured_hidden = Json::array();
  for (const bool hidden : view.board.red_captured_hidden) {
    red_captured_hidden.push_back(hidden);
  }

  Json black_captured = Json::array();
  for (const auto pt : view.board.black_captured) {
    black_captured.push_back(static_cast<int>(pt));
  }

  Json black_captured_hidden = Json::array();
  for (const bool hidden : view.board.black_captured_hidden) {
    black_captured_hidden.push_back(hidden);
  }

  return Json{
      {"room_id", view.room_id},
      {"match_id", view.match_id},
      {"state", static_cast<int>(view.state)},
      {"mode", static_cast<int>(view.board.mode)},
      {"seq_version", view.board.seq_version},
      {"current_turn", static_cast<int>(view.board.current_turn)},
      {"move_count", view.board.move_count},
      {"winner", static_cast<int>(view.winner)},
      {"game_over_reason", static_cast<int>(view.game_over_reason)},
      {"red_player",
       Json{
           {"uid", view.red_player.uid},
           {"nickname", view.red_player.nickname},
           {"online", view.red_player.online},
           {"total_left_ms", view.red_player.total_left_ms},
           {"step_left_ms", view.red_player.step_left_ms},
       }},
      {"black_player",
       Json{
           {"uid", view.black_player.uid},
           {"nickname", view.black_player.nickname},
           {"online", view.black_player.online},
           {"total_left_ms", view.black_player.total_left_ms},
           {"step_left_ms", view.black_player.step_left_ms},
       }},
      {"pieces", std::move(pieces)},
      {"red_captured", std::move(red_captured)},
      {"red_captured_hidden", std::move(red_captured_hidden)},
      {"black_captured", std::move(black_captured)},
      {"black_captured_hidden", std::move(black_captured_hidden)},
  };
}

}  // namespace

int main() {
  std::ios::sync_with_stdio(false);
  std::cin.tie(nullptr);

  // 注意：stdout 专用于与 Go Gateway 的 JSON-Line 协议通信，严禁向 stdout
  // 打印任何日志。
  std::mutex out_mu;
  auto write_json = [&out_mu](const Json& payload) {
    const std::string line = payload.dump();
    std::lock_guard<std::mutex> lock(out_mu);
    std::cout << line << "\n" << std::flush;
  };

  xiangqi::StdTimerScheduler scheduler;
  xiangqi::ai::SearchEngine ai_engine;
  xiangqi::RoomManager room_manager(
      &scheduler, [&write_json](const xiangqi::RoomEvent& ev) {
        if (ev.type != xiangqi::RoomEvent::Type::kGameOver) return;
        // 仅对异步超时判负主动推送事件，同步走子/认输结果已在响应体中返回
        if (ev.reason != xiangqi::GameOverReason::kStepTimeout &&
            ev.reason != xiangqi::GameOverReason::kTotalTimeout &&
            ev.reason != xiangqi::GameOverReason::kDisconnectTimeout) {
          return;
        }
        write_json(Json{
            {"type", "event"},
            {"event", "game_over"},
            {"room_id", ev.room_id},
            {"match_id", ev.match_id},
            {"red_uid", ev.red_uid},
            {"black_uid", ev.black_uid},
            {"winner", static_cast<int>(ev.winner)},
            {"reason", static_cast<int>(ev.reason)},
        });
      });

  std::string line;
  while (std::getline(std::cin, line)) {
    if (line.empty()) continue;

    const Json req =
        Json::parse(line, /*cb=*/nullptr, /*allow_exceptions=*/false);
    if (req.is_discarded() || !req.is_object()) {
      write_json(Json{
          {"type", "resp"},
          {"req_id", 0},
          {"ok", false},
          {"error", "invalid json"},
      });
      continue;
    }

    const int64_t req_id = GetInt(req, "req_id", 0);
    const std::string op = GetString(req, "op");

    auto send_err = [&](const std::string& msg) {
      write_json(Json{
          {"type", "resp"},
          {"req_id", req_id},
          {"ok", false},
          {"error", msg},
      });
    };

    if (op == "ping") {
      write_json(Json{
          {"type", "resp"},
          {"req_id", req_id},
          {"ok", true},
          {"pong", true},
      });
      continue;
    }

    if (op == "create_room") {
      const std::string room_id = GetString(req, "room_id");
      const std::string match_id = GetString(req, "match_id");
      if (room_id.empty()) {
        send_err("room_id is required");
        continue;
      }

      xiangqi::RoomPlayer red{};
      red.uid = GetInt(req, "red_uid", 0);
      red.nickname = GetString(req, "red_nickname");
      red.side = xiangqi::Side::kRed;

      xiangqi::RoomPlayer black{};
      black.uid = GetInt(req, "black_uid", 0);
      black.nickname = GetString(req, "black_nickname");
      black.side = xiangqi::Side::kBlack;

      xiangqi::RoomConfig cfg{};
      if (GetBool(req, "unlimited_time", false)) {
        cfg.step_timeout_ms = 0;
        cfg.total_timeout_ms = 0;
      } else {
        const int64_t step_ms = GetInt(req, "step_timeout_ms", 0);
        if (step_ms > 0) {
          cfg.step_timeout_ms = static_cast<uint64_t>(step_ms);
        }
        const int64_t total_ms = GetInt(req, "total_timeout_ms", 0);
        if (total_ms > 0) {
          cfg.total_timeout_ms = static_cast<uint64_t>(total_ms);
        }
      }
      const int64_t dc_ms = GetInt(req, "disconnect_timeout_ms", 0);
      if (dc_ms > 0) {
        cfg.disconnect_timeout_ms = static_cast<uint64_t>(dc_ms);
      }

      const int mode_int = static_cast<int>(GetInt(req, "mode", 1));
      const xiangqi::GameMode mode =
          (mode_int == 2) ? xiangqi::GameMode::kXiangqi
                          : (mode_int == 3 ? xiangqi::GameMode::kBanqi
                                           : xiangqi::GameMode::kJieqi);

      auto room =
          room_manager.CreateRoom(room_id, match_id, mode, red, black, cfg);
      const auto view = room->FullSnapshotFor(red.uid);
      write_json(Json{
          {"type", "resp"},
          {"req_id", req_id},
          {"ok", true},
          {"snapshot", BuildSnapshotJson(view)},
      });
      continue;
    }

    if (op == "join_room") {
      const std::string room_id = GetString(req, "room_id");
      auto room = room_manager.FindRoom(room_id);
      if (!room) {
        send_err("room not found");
        continue;
      }

      xiangqi::RoomPlayer player{};
      player.uid = GetInt(req, "uid", 0);
      player.nickname = GetString(req, "nickname");

      std::string reason;
      if (!room->JoinPlayer(player, &reason)) {
        send_err(reason);
        continue;
      }
      const auto view = room->FullSnapshotFor(player.uid);
      write_json(Json{
          {"type", "resp"},
          {"req_id", req_id},
          {"ok", true},
          {"snapshot", BuildSnapshotJson(view)},
      });
      continue;
    }

    if (op == "get_snapshot") {
      const std::string room_id = GetString(req, "room_id");
      const int64_t viewer_uid = GetInt(req, "viewer_uid", 0);
      auto room = room_manager.FindRoom(room_id);
      if (!room) {
        send_err("room not found");
        continue;
      }
      const auto view = room->FullSnapshotFor(viewer_uid);
      write_json(Json{
          {"type", "resp"},
          {"req_id", req_id},
          {"ok", true},
          {"snapshot", BuildSnapshotJson(view)},
      });
      continue;
    }

    if (op == "submit_move") {
      const std::string room_id = GetString(req, "room_id");
      const int64_t uid = GetInt(req, "uid", 0);
      auto room = room_manager.FindRoom(room_id);
      if (!room) {
        send_err("room not found");
        continue;
      }

      const xiangqi::Move move{
          .from =
              xiangqi::Position{static_cast<int>(GetInt(req, "from_row", -1)),
                                static_cast<int>(GetInt(req, "from_col", -1))},
          .to = xiangqi::Position{static_cast<int>(GetInt(req, "to_row", -1)),
                                  static_cast<int>(GetInt(req, "to_col", -1))},
      };

      const xiangqi::MoveResult res = room->SubmitMove(uid, move);
      if (!res.ok) {
        send_err(res.error_message);
        continue;
      }

      const auto view = room->FullSnapshotFor(uid);
      write_json(Json{
          {"type", "resp"},
          {"req_id", req_id},
          {"ok", true},
          {"revealed", res.revealed},
          {"revealed_piece", static_cast<int>(res.revealed_piece)},
          {"captured", res.captured},
          {"captured_piece", static_cast<int>(res.captured_piece)},
          {"captured_was_hidden", res.captured_was_hidden},
          {"is_check", res.is_check},
          {"game_over", res.game_over},
          {"winner", static_cast<int>(res.winner)},
          {"reason", static_cast<int>(res.game_over_reason)},
          {"snapshot", BuildSnapshotJson(view)},
      });
      continue;
    }

    if (op == "undo_move") {
      const std::string room_id = GetString(req, "room_id");
      const int64_t uid = GetInt(req, "uid", 0);
      const int steps = static_cast<int>(GetInt(req, "steps", 1));
      auto room = room_manager.FindRoom(room_id);
      if (!room) {
        send_err("room not found");
        continue;
      }
      if (uid != 0) {
        const auto pre = room->FullSnapshotFor(uid);
        if (uid != pre.red_player.uid && uid != pre.black_player.uid) {
          send_err("player not in room");
          continue;
        }
      }

      std::string reason;
      if (!room->UndoMoves(steps, &reason)) {
        send_err(reason);
        continue;
      }

      const auto view = room->FullSnapshotFor(uid);
      write_json(Json{
          {"type", "resp"},
          {"req_id", req_id},
          {"ok", true},
          {"snapshot", BuildSnapshotJson(view)},
      });
      continue;
    }

    if (op == "resign") {
      const std::string room_id = GetString(req, "room_id");
      const int64_t uid = GetInt(req, "uid", 0);
      auto room = room_manager.FindRoom(room_id);
      if (!room) {
        send_err("room not found");
        continue;
      }

      xiangqi::GameOverInfo info{};
      std::string reason;
      if (!room->Resign(uid, &info, &reason)) {
        send_err(reason);
        continue;
      }

      write_json(Json{
          {"type", "resp"},
          {"req_id", req_id},
          {"ok", true},
          {"room_id", info.room_id},
          {"match_id", info.match_id},
          {"red_uid", info.red_uid},
          {"black_uid", info.black_uid},
          {"winner", static_cast<int>(info.winner)},
          {"reason", static_cast<int>(info.reason)},
      });
      continue;
    }

    if (op == "update_presence") {
      const std::string room_id = GetString(req, "room_id");
      const int64_t uid = GetInt(req, "uid", 0);
      const bool online = GetBool(req, "online", true);
      auto room = room_manager.FindRoom(room_id);
      if (!room) {
        send_err("room not found");
        continue;
      }
      if (!room->UpdatePresence(uid, online)) {
        send_err("player not in room");
        continue;
      }
      write_json(Json{
          {"type", "resp"},
          {"req_id", req_id},
          {"ok", true},
      });
      continue;
    }

    if (op == "remove_room") {
      const std::string room_id = GetString(req, "room_id");
      room_manager.RemoveRoom(room_id);
      write_json(Json{
          {"type", "resp"},
          {"req_id", req_id},
          {"ok", true},
      });
      continue;
    }

    if (op == "compute_ai_move") {
      const std::string room_id = GetString(req, "room_id");
      auto room = room_manager.FindRoom(room_id);
      if (!room) {
        send_err("room not found");
        continue;
      }

      // 严格防透视：AI 仅接收自身视角的脱敏局面（仅可见自己吃掉的对方暗子，
      // 不可见对手吃掉的己方暗子及棋盘上任何未翻暗子真实身份）。
      const auto probe = room->FullSnapshotFor(0);
      const int raw_side = static_cast<int>(GetInt(req, "ai_side", 0));
      xiangqi::Side ai_side = probe.board.current_turn;
      if (raw_side == static_cast<int>(xiangqi::Side::kRed)) {
        ai_side = xiangqi::Side::kRed;
      } else if (raw_side == static_cast<int>(xiangqi::Side::kBlack)) {
        ai_side = xiangqi::Side::kBlack;
      }
      const int64_t ai_viewer_uid = (ai_side == xiangqi::Side::kRed)
                                        ? probe.red_player.uid
                                        : probe.black_player.uid;
      const auto view = room->FullSnapshotFor(ai_viewer_uid);

      const int raw_diff = static_cast<int>(GetInt(req, "difficulty", 2));
      xiangqi::ai::SearchConfig ai_cfg{};
      if (raw_diff <= 1) {
        ai_cfg.difficulty = xiangqi::ai::Difficulty::kEasy;
        ai_cfg.worker_threads = 1;
      } else if (raw_diff >= 3) {
        ai_cfg.difficulty = xiangqi::ai::Difficulty::kMaster;
        ai_cfg.worker_threads = std::clamp(
            static_cast<int32_t>(GetInt(req, "worker_threads", 4)), 1, 16);
      } else {
        ai_cfg.difficulty = xiangqi::ai::Difficulty::kMedium;
        ai_cfg.worker_threads = 1;
      }
      const int64_t budget = GetInt(req, "time_budget_ms", 1000);
      if (budget > 0) {
        ai_cfg.time_budget_ms = static_cast<int32_t>(budget);
      }

      const xiangqi::ai::SearchOutput out =
          ai_engine.ComputeBestMove(view.board, ai_side, ai_cfg);
      if (!out.best_move.from.IsValidXiangqi() ||
          !out.best_move.to.IsValidXiangqi()) {
        send_err("no legal move available");
        continue;
      }

      write_json(Json{
          {"type", "resp"},
          {"req_id", req_id},
          {"ok", true},
          {"from_row", out.best_move.from.row},
          {"from_col", out.best_move.from.col},
          {"to_row", out.best_move.to.row},
          {"to_col", out.best_move.to.col},
          {"winrate_estimate", out.winrate_estimate},
          {"search_depth", out.search_depth},
          {"nodes_searched", out.nodes_searched},
          {"elapsed_ms", out.elapsed_ms},
      });
      continue;
    }

    send_err("unknown op: " + op);
  }

  return 0;
}
