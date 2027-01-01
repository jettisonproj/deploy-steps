import logging

logging.addLevelName(logging.DEBUG, "\033[32mDBUG\033[0m")
logging.addLevelName(logging.INFO, "\033[34mINFO\033[0m")
logging.addLevelName(logging.WARNING, "\033[33mWARN\033[0m")
logging.addLevelName(logging.ERROR, "\033[31mEROR\033[0m")
logging.basicConfig(level=logging.DEBUG, format="%(levelname)s %(message)s")

log = logging.getLogger()

if __name__ == "__main__":
    log.debug("Debug message")
    log.info("Info message")
    log.warning("Warning message")
    log.error("Error message")
