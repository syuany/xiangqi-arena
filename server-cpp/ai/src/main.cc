#include <iostream>

#include "xiangqi/ai/search_engine.h"

int main() {
  xiangqi::ai::SearchEngine engine;
  (void)engine;
  std::cout << "[ai_server] C++20 ChessAI service skeleton ready\n";
  std::cout << "[ai_server] TODO: mount gRPC ChessAIService on 0.0.0.0:50052 "
               "after `make proto`\n";
  return 0;
}
