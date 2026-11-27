#include <algorithm>
#include <cctype>
#include <cstddef>
#include <cstdint>
#include <cstdlib>
#include <iomanip>
#include <iostream>
#include <mutex>
#include <sstream>
#include <string>
#include <unordered_map>
#include <utility>

#include "xiangqi/ai/search_engine.h"
#include "xiangqi/battle/room_manager.h"
#include "xiangqi/common/std_timer_scheduler.h"

namespace {

// 轻量扁平 JSON 对象解析器（仅用于 stdin JSON-Line 桥接请求，零第三方依赖）
struct JsonMap {
  std::unordered_map<std::string, std::string> strings;
  std::unordered_map<std::string, int64_t> ints;
  std::unordered_map<std::string, bool> bools;

  std::string GetString(const std::string& key,
                        const std::string& def = "") const {
    auto it = strings.find(key);
    return it == strings.end() ? def : it->second;
  }

  int64_t GetInt(const std::string& key, int64_t def = 0) const {
    auto it = ints.find(key);
    return it == ints.end() ? def : it->second;
  }

  bool GetBool(const std::string& key, bool def = false) const {
    auto it = bools.find(key);
    return it == bools.end() ? def : it->second;
  }
};

void SkipWs(const std::string& s, size_t* i) {
  while (*i < s.size() && std::isspace(static_cast<unsigned char>(s[*i]))) {
    ++(*i);
  }
}

bool ParseJsonString(const std::string& s, size_t* i, std::string* out) {
  if (*i >= s.size() || s[*i] != '"') return false;
  ++(*i);
  out->clear();
  while (*i < s.size()) {
    char ch = s[(*i)++];
    if (ch == '"') return true;
    if (ch == '\\') {
      if (*i >= s.size()) return false;
      char esc = s[(*i)++];
      switch (esc) {
        case '"':
          out->push_back('"');
          break;
        case '\\':
          out->push_back('\\');
          break;
        case '/':
          out->push_back('/');
          break;
        case 'n':
          out->push_back('\n');
          break;
        case 'r':
          out->push_back('\r');
          break;
        case 't':
          out->push_back('\t');
          break;
        default:
          out->push_back(esc);
          break;
      }
    } else {
      out->push_back(ch);
    }
  }
  return false;
}

bool ParseFlatJsonObject(const std::string& line, JsonMap* out) {
  size_t i = 0;
  SkipWs(line, &i);
  if (i >= line.size() || line[i] != '{') return false;
  ++i;

  while (i < line.size()) {
    SkipWs(line, &i);
    if (i < line.size() && line[i] == '}') {
      return true;
    }
    std::string key;
    if (!ParseJsonString(line, &i, &key)) return false;

    SkipWs(line, &i);
    if (i >= line.size() || line[i] != ':') return false;
    ++i;
    SkipWs(line, &i);
    if (i >= line.size()) return false;

    if (line[i] == '"') {
      std::string val;
      if (!ParseJsonString(line, &i, &val)) return false;
      out->strings[key] = std::move(val);
    } else if (line.compare(i, 4, "true") == 0) {
      out->bools[key] = true;
      i += 4;
    } else if (line.compare(i, 5, "false") == 0) {
      out->bools[key] = false;
      i += 5;
    } else if (line.compare(i, 4, "null") == 0) {
      i += 4;
    } else if (line[i] == '-' ||
               std::isdigit(static_cast<unsigned char>(line[i]))) {
      const char* start = line.c_str() + i;
      char* end = nullptr;
      const long long num = std::strtoll(start, &end, 10);
      if (end == start) return false;
      out->ints[key] = static_cast<int64_t>(num);
      i = static_cast<size_t>(end - line.c_str());
    } else {
      return false;
    }

    SkipWs(line, &i);
    if (i < line.size() && line[i] == ',') {
      ++i;
      continue;
    }
    if (i < line.size() && line[i] == '}') {
      return true;
    }
    return false;
  }
  return false;
}

std::string EscapeJson(const std::string& s) {
  std::string out;
  out.reserve(s.size() + 8);
  for (unsigned char ch : s) {
    switch (ch) {
      case '"':
        out += "\\\"";
        break;
      case '\\':
        out += "\\\\";
        break;
      case '\n':
        out += "\\n";
        break;
      case '\r':
        out += "\\r";
        break;
      case '\t':
        out += "\\t";
        break;
      default:
        if (ch < 0x20) {
          out += ' ';
        } else {
          out.push_back(static_cast<char>(ch));
        }
        break;
    }
  }
  return out;
}

std::string SerializeSnapshotJson(const xiangqi::RoomSnapshotView& view) {
  std::ostringstream os;
  os << "{" << "\"room_id\":\"" << EscapeJson(view.room_id) << "\","
     << "\"match_id\":\"" << EscapeJson(view.match_id) << "\","
     << "\"state\":" << static_cast<int>(view.state) << ","
     << "\"mode\":" << static_cast<int>(view.board.mode) << ","
     << "\"seq_version\":" << view.board.seq_version << ","
     << "\"current_turn\":" << static_cast<int>(view.board.current_turn) << ","
     << "\"move_count\":" << view.board.move_count << ","
     << "\"winner\":" << static_cast<int>(view.winner) << ","
     << "\"game_over_reason\":" << static_cast<int>(view.game_over_reason)
     << "," << "\"red_player\":{" << "\"uid\":" << view.red_player.uid << ","
     << "\"nickname\":\"" << EscapeJson(view.red_player.nickname) << "\","
     << "\"online\":" << (view.red_player.online ? "true" : "false") << ","
     << "\"total_left_ms\":" << view.red_player.total_left_ms << ","
     << "\"step_left_ms\":" << view.red_player.step_left_ms << "},"
     << "\"black_player\":{" << "\"uid\":" << view.black_player.uid << ","
     << "\"nickname\":\"" << EscapeJson(view.black_player.nickname) << "\","
     << "\"online\":" << (view.black_player.online ? "true" : "false") << ","
     << "\"total_left_ms\":" << view.black_player.total_left_ms << ","
     << "\"step_left_ms\":" << view.black_player.step_left_ms << "},"
     << "\"pieces\":[";

  for (size_t idx = 0; idx < view.board.pieces.size(); ++idx) {
    const auto& p = view.board.pieces[idx];
    if (idx > 0) os << ",";
    // 防透视最终兜底：未翻暗子一律序列化为 PieceType::kHidden (1)
    const int vis_type = p.is_hidden
                             ? static_cast<int>(xiangqi::PieceType::kHidden)
                             : static_cast<int>(p.visible_type);
    os << "{" << "\"piece_id\":" << p.piece_id << ","
       << "\"side\":" << static_cast<int>(p.side) << ","
       << "\"type\":" << vis_type << ","
       << "\"is_hidden\":" << (p.is_hidden ? "true" : "false") << ","
       << "\"row\":" << p.pos.row << "," << "\"col\":" << p.pos.col << "}";
  }

  os << "],\"red_captured\":[";
  for (size_t idx = 0; idx < view.board.red_captured.size(); ++idx) {
    if (idx > 0) os << ",";
    os << static_cast<int>(view.board.red_captured[idx]);
  }
  os << "],\"black_captured\":[";
  for (size_t idx = 0; idx < view.board.black_captured.size(); ++idx) {
    if (idx > 0) os << ",";
    os << static_cast<int>(view.board.black_captured[idx]);
  }
  os << "]}";
  return os.str();
}

}  // namespace

int main() {
  std::ios::sync_with_stdio(false);
  std::cin.tie(nullptr);

  std::mutex out_mu;
  auto write_line = [&out_mu](const std::string& json_line) {
    std::lock_guard<std::mutex> lock(out_mu);
    std::cout << json_line << "\n" << std::flush;
  };

  xiangqi::StdTimerScheduler scheduler;
  xiangqi::ai::SearchEngine ai_engine;
  xiangqi::RoomManager room_manager(
      &scheduler, [&write_line](const xiangqi::RoomEvent& ev) {
        if (ev.type != xiangqi::RoomEvent::Type::kGameOver) return;
        // 仅对异步超时判负主动推送事件，同步走子/认输结果已在响应体中返回
        if (ev.reason != xiangqi::GameOverReason::kStepTimeout &&
            ev.reason != xiangqi::GameOverReason::kTotalTimeout &&
            ev.reason != xiangqi::GameOverReason::kDisconnectTimeout) {
          return;
        }
        std::ostringstream os;
        os << "{" << "\"type\":\"event\"," << "\"event\":\"game_over\","
           << "\"room_id\":\"" << EscapeJson(ev.room_id) << "\","
           << "\"match_id\":\"" << EscapeJson(ev.match_id) << "\","
           << "\"red_uid\":" << ev.red_uid << ","
           << "\"black_uid\":" << ev.black_uid << ","
           << "\"winner\":" << static_cast<int>(ev.winner) << ","
           << "\"reason\":" << static_cast<int>(ev.reason) << "}";
        write_line(os.str());
      });

  std::string line;
  while (std::getline(std::cin, line)) {
    if (line.empty()) continue;

    JsonMap req;
    if (!ParseFlatJsonObject(line, &req)) {
      write_line(
          "{\"type\":\"resp\",\"req_id\":0,\"ok\":false,\"error\":\"invalid "
          "json\"}");
      continue;
    }

    const int64_t req_id = req.GetInt("req_id", 0);
    const std::string op = req.GetString("op");

    auto send_err = [&](const std::string& msg) {
      std::ostringstream os;
      os << "{\"type\":\"resp\",\"req_id\":" << req_id
         << ",\"ok\":false,\"error\":\"" << EscapeJson(msg) << "\"}";
      write_line(os.str());
    };

    if (op == "ping") {
      std::ostringstream os;
      os << "{\"type\":\"resp\",\"req_id\":" << req_id
         << ",\"ok\":true,\"pong\":true}";
      write_line(os.str());
      continue;
    }

    if (op == "create_room") {
      const std::string room_id = req.GetString("room_id");
      const std::string match_id = req.GetString("match_id");
      if (room_id.empty()) {
        send_err("room_id is required");
        continue;
      }

      xiangqi::RoomPlayer red{};
      red.uid = req.GetInt("red_uid", 0);
      red.nickname = req.GetString("red_nickname");
      red.side = xiangqi::Side::kRed;

      xiangqi::RoomPlayer black{};
      black.uid = req.GetInt("black_uid", 0);
      black.nickname = req.GetString("black_nickname");
      black.side = xiangqi::Side::kBlack;

      xiangqi::RoomConfig cfg{};
      if (req.GetBool("unlimited_time", false)) {
        cfg.step_timeout_ms = 0;
        cfg.total_timeout_ms = 0;
      } else {
        if (req.GetInt("step_timeout_ms", 0) > 0) {
          cfg.step_timeout_ms =
              static_cast<uint64_t>(req.GetInt("step_timeout_ms"));
        }
        if (req.GetInt("total_timeout_ms", 0) > 0) {
          cfg.total_timeout_ms =
              static_cast<uint64_t>(req.GetInt("total_timeout_ms"));
        }
      }
      if (req.GetInt("disconnect_timeout_ms", 0) > 0) {
        cfg.disconnect_timeout_ms =
            static_cast<uint64_t>(req.GetInt("disconnect_timeout_ms"));
      }

      const int mode_int = static_cast<int>(req.GetInt("mode", 1));
      const xiangqi::GameMode mode =
          (mode_int == 2) ? xiangqi::GameMode::kXiangqi
                          : (mode_int == 3 ? xiangqi::GameMode::kBanqi
                                           : xiangqi::GameMode::kJieqi);

      auto room =
          room_manager.CreateRoom(room_id, match_id, mode, red, black, cfg);
      const auto view = room->FullSnapshotFor(red.uid);
      std::ostringstream os;
      os << "{\"type\":\"resp\",\"req_id\":" << req_id
         << ",\"ok\":true,\"snapshot\":" << SerializeSnapshotJson(view) << "}";
      write_line(os.str());
      continue;
    }

    if (op == "join_room") {
      const std::string room_id = req.GetString("room_id");
      auto room = room_manager.FindRoom(room_id);
      if (!room) {
        send_err("room not found");
        continue;
      }

      xiangqi::RoomPlayer player{};
      player.uid = req.GetInt("uid", 0);
      player.nickname = req.GetString("nickname");

      std::string reason;
      if (!room->JoinPlayer(player, &reason)) {
        send_err(reason);
        continue;
      }
      const auto view = room->FullSnapshotFor(player.uid);
      std::ostringstream os;
      os << "{\"type\":\"resp\",\"req_id\":" << req_id
         << ",\"ok\":true,\"snapshot\":" << SerializeSnapshotJson(view) << "}";
      write_line(os.str());
      continue;
    }

    if (op == "get_snapshot") {
      const std::string room_id = req.GetString("room_id");
      const int64_t viewer_uid = req.GetInt("viewer_uid", 0);
      auto room = room_manager.FindRoom(room_id);
      if (!room) {
        send_err("room not found");
        continue;
      }
      const auto view = room->FullSnapshotFor(viewer_uid);
      std::ostringstream os;
      os << "{\"type\":\"resp\",\"req_id\":" << req_id
         << ",\"ok\":true,\"snapshot\":" << SerializeSnapshotJson(view) << "}";
      write_line(os.str());
      continue;
    }

    if (op == "submit_move") {
      const std::string room_id = req.GetString("room_id");
      const int64_t uid = req.GetInt("uid", 0);
      auto room = room_manager.FindRoom(room_id);
      if (!room) {
        send_err("room not found");
        continue;
      }

      const xiangqi::Move move{
          .from =
              xiangqi::Position{static_cast<int>(req.GetInt("from_row", -1)),
                                static_cast<int>(req.GetInt("from_col", -1))},
          .to = xiangqi::Position{static_cast<int>(req.GetInt("to_row", -1)),
                                  static_cast<int>(req.GetInt("to_col", -1))},
      };

      const xiangqi::MoveResult res = room->SubmitMove(uid, move);
      if (!res.ok) {
        send_err(res.error_message);
        continue;
      }

      const auto view = room->FullSnapshotFor(uid);
      std::ostringstream os;
      os << "{\"type\":\"resp\",\"req_id\":" << req_id << ",\"ok\":true,"
         << "\"revealed\":" << (res.revealed ? "true" : "false") << ","
         << "\"revealed_piece\":" << static_cast<int>(res.revealed_piece) << ","
         << "\"captured\":" << (res.captured ? "true" : "false") << ","
         << "\"captured_piece\":" << static_cast<int>(res.captured_piece) << ","
         << "\"is_check\":" << (res.is_check ? "true" : "false") << ","
         << "\"game_over\":" << (res.game_over ? "true" : "false") << ","
         << "\"winner\":" << static_cast<int>(res.winner) << ","
         << "\"reason\":" << static_cast<int>(res.game_over_reason) << ","
         << "\"snapshot\":" << SerializeSnapshotJson(view) << "}";
      write_line(os.str());
      continue;
    }

    if (op == "resign") {
      const std::string room_id = req.GetString("room_id");
      const int64_t uid = req.GetInt("uid", 0);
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

      std::ostringstream os;
      os << "{\"type\":\"resp\",\"req_id\":" << req_id << ",\"ok\":true,"
         << "\"room_id\":\"" << EscapeJson(info.room_id) << "\","
         << "\"match_id\":\"" << EscapeJson(info.match_id) << "\","
         << "\"red_uid\":" << info.red_uid << ","
         << "\"black_uid\":" << info.black_uid << ","
         << "\"winner\":" << static_cast<int>(info.winner) << ","
         << "\"reason\":" << static_cast<int>(info.reason) << "}";
      write_line(os.str());
      continue;
    }

    if (op == "update_presence") {
      const std::string room_id = req.GetString("room_id");
      const int64_t uid = req.GetInt("uid", 0);
      const bool online = req.GetBool("online", true);
      auto room = room_manager.FindRoom(room_id);
      if (!room) {
        send_err("room not found");
        continue;
      }
      if (!room->UpdatePresence(uid, online)) {
        send_err("player not in room");
        continue;
      }
      std::ostringstream os;
      os << "{\"type\":\"resp\",\"req_id\":" << req_id << ",\"ok\":true}";
      write_line(os.str());
      continue;
    }

    if (op == "remove_room") {
      const std::string room_id = req.GetString("room_id");
      room_manager.RemoveRoom(room_id);
      std::ostringstream os;
      os << "{\"type\":\"resp\",\"req_id\":" << req_id << ",\"ok\":true}";
      write_line(os.str());
      continue;
    }

    if (op == "compute_ai_move") {
      const std::string room_id = req.GetString("room_id");
      auto room = room_manager.FindRoom(room_id);
      if (!room) {
        send_err("room not found");
        continue;
      }

      // 严格防透视：AI 仅接收 FullSnapshotFor(0) 脱敏局面，绝不接触暗子真实身份
      const auto view = room->FullSnapshotFor(0);
      const int raw_side = static_cast<int>(req.GetInt("ai_side", 0));
      xiangqi::Side ai_side = view.board.current_turn;
      if (raw_side == static_cast<int>(xiangqi::Side::kRed)) {
        ai_side = xiangqi::Side::kRed;
      } else if (raw_side == static_cast<int>(xiangqi::Side::kBlack)) {
        ai_side = xiangqi::Side::kBlack;
      }

      const int raw_diff = static_cast<int>(req.GetInt("difficulty", 2));
      xiangqi::ai::SearchConfig ai_cfg{};
      if (raw_diff <= 1) {
        ai_cfg.difficulty = xiangqi::ai::Difficulty::kEasy;
        ai_cfg.worker_threads = 1;
      } else if (raw_diff >= 3) {
        ai_cfg.difficulty = xiangqi::ai::Difficulty::kMaster;
        ai_cfg.worker_threads = std::clamp(
            static_cast<int32_t>(req.GetInt("worker_threads", 4)), 1, 16);
      } else {
        ai_cfg.difficulty = xiangqi::ai::Difficulty::kMedium;
        ai_cfg.worker_threads = 1;
      }
      const int64_t budget = req.GetInt("time_budget_ms", 1000);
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

      std::ostringstream os;
      os << std::fixed << std::setprecision(4)
         << "{\"type\":\"resp\",\"req_id\":" << req_id << ",\"ok\":true,"
         << "\"from_row\":" << out.best_move.from.row << ","
         << "\"from_col\":" << out.best_move.from.col << ","
         << "\"to_row\":" << out.best_move.to.row << ","
         << "\"to_col\":" << out.best_move.to.col << ","
         << "\"winrate_estimate\":" << out.winrate_estimate << ","
         << "\"search_depth\":" << out.search_depth << ","
         << "\"nodes_searched\":" << out.nodes_searched << ","
         << "\"elapsed_ms\":" << out.elapsed_ms << "}";
      write_line(os.str());
      continue;
    }

    send_err("unknown op: " + op);
  }

  return 0;
}
